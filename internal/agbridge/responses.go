package agbridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net/http"
	"strings"
	"time"
)

const (
	maxRequestBody    = 32 << 20
	maxTextEvent      = 4 << 20
	maxAttempts       = 8
	maxEmptyReplays   = 2
	backoffBase       = 100 * time.Millisecond
	backoffCap        = 2 * time.Second
	defaultInProgress = 60 * time.Second
	defaultFirstChunk = 200 * time.Second // wait for Google's first meaningful chunk
	defaultChunkIdle  = 180 * time.Second // wait between Google's chunks
)

var (
	// All read as transient: the account is set aside for a short while.
	errEmptyStream = fmt.Errorf("cloud code: empty answer: %w", io.ErrUnexpectedEOF)
	errTruncated   = fmt.Errorf("cloud code: answer ended early: %w", io.ErrUnexpectedEOF)
	errStalled     = fmt.Errorf("cloud code: answer stalled: %w", io.ErrUnexpectedEOF)
)

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeError answers before the stream with {"error":{type,code,message,...}}.
func writeError(w http.ResponseWriter, status int, typ, code, msg string, resetsAt int64) {
	e := map[string]any{"type": typ, "code": code, "message": msg}
	if resetsAt > 0 {
		e["resets_at"] = resetsAt
	}
	b, _ := json.Marshal(map[string]any{"error": e})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func (b *Bridge) offers(model string) bool {
	for _, m := range b.Models() {
		if m.ID == model {
			return true
		}
	}
	return false
}

// mayOffer is offers, or true while a usable account's model list is not
// known yet: pick then decides, as it treats such an account as one that may
// serve the model.
func (b *Bridge) mayOffer(model string) bool {
	if b.offers(model) {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range b.accts {
		if a.usable() && !a.modelsKnown {
			return true
		}
	}
	return false
}

func (b *Bridge) inProgressEvery() time.Duration {
	if b.opts.inProgressEvery > 0 {
		return b.opts.inProgressEvery
	}
	return defaultInProgress
}

// firstChunkLimit is how long an attempt waits for Google's first meaningful
// chunk, headers included.
func (b *Bridge) firstChunkLimit() time.Duration {
	if b.opts.firstChunkLimit > 0 {
		return b.opts.firstChunkLimit
	}
	return defaultFirstChunk
}

// chunkIdleLimit is how long an answer may go without a chunk once it started.
func (b *Bridge) chunkIdleLimit() time.Duration {
	if b.opts.chunkIdleLimit > 0 {
		return b.opts.chunkIdleLimit
	}
	return defaultChunkIdle
}

// handleResponses serves POST /v1/responses: Codex's Responses request,
// answered as an SSE stream from Cloud Code, failing over between accounts
// until the first output reaches Codex.
func (b *Bridge) handleResponses(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody+1))
	if err != nil || len(raw) > maxRequestBody {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_request_error", "The request body is unreadable or too large.", 0)
		return
	}
	var req responsesRequest
	if json.Unmarshal(raw, &req) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_request_error", "The request body is not valid JSON.", 0)
		return
	}
	if len(req.Input) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_request_error", "The request has no input.", 0)
		return
	}
	if !b.mayOffer(req.Model) {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "model_not_found", "No Google account can use "+req.Model+".", 0)
		return
	}
	gr, meta, err := translate(req, req.Model)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_request_error", "The request has no input.", 0)
		return
	}
	if b.ctx.Err() != nil {
		writeError(w, http.StatusServiceUnavailable, "server_error", "server_error", "The bridge is shutting down.", 0)
		return
	}
	wire := wireModel(req.Model)
	conv := conversationKey(req)
	rr := &responseRun{
		b: b, w: w, ctx: r.Context(), model: req.Model, wire: wire, conv: conv, gr: gr, meta: meta,
		st: b.sessions.begin(conv, wire, firstUserText(req.Input), b.now()),
		id: "resp_" + randHex(8), created: time.Now().Unix(), every: b.inProgressEvery(),
		callIDs: map[string]bool{},
	}
	rr.flusher, _ = w.(http.Flusher)
	rr.timer = time.NewTimer(rr.every)
	defer rr.timer.Stop()
	rr.serve()
}

// responseRun is one /v1/responses request. Only the handler goroutine
// touches it.
type responseRun struct {
	b           *Bridge
	w           http.ResponseWriter
	flusher     http.Flusher
	ctx         context.Context
	model, wire string // the logical model (also the pool key) and its wire id
	conv        string
	gr          geminiRequest
	meta        toolMeta
	st          sessionState

	timer *time.Timer // fires after every without upstream bytes
	every time.Duration

	committed   bool // headers, response.created and response.in_progress are out
	seq         int
	id          string
	created     int64
	next        int              // next output_index
	items       []map[string]any // every output_item.done item
	rs          *openItem        // open reasoning item
	msg         *openItem        // open message item
	usage       usage
	finish      string
	callIDs     map[string]bool
	sawResponse string // last responseId of the attempt
}

type openItem struct {
	id    string
	index int
	text  strings.Builder
	sig   string // reasoning: the thought signature
}

// serve runs the attempt loop: up to maxAttempts upstream calls, replaying
// an empty stream twice on one account, then moving to the next account with
// backoff, as long as no output has been sent.
func (rr *responseRun) serve() {
	rf := rr.b.rotate(rr.ctx, rr.model, rr.model, rr.sleep, rr.attempt)
	if rf != nil {
		rr.refuse(rf.status, rf.typ, rf.code, rf.streamCode, rf.msg, rf.resetsAt)
	}
}

// refusal is how a request that no account answered ends before any output.
type refusal struct {
	status          int
	typ, code       string
	streamCode, msg string
	resetsAt        int64
}

func serverRefusal(msg string) *refusal {
	return &refusal{http.StatusBadGateway, "server_error", "server_error", "server_error", msg, 0}
}

// rotate runs attempt on accounts picked for key until one answers (done)
// or the request cannot go on, up to maxAttempts calls: an empty stream is
// replayed twice on one account, then the next account follows after a
// backoff. Failures report to the pool under key. model is the name the
// refusals use. It returns nil when attempt answered or the client left,
// else why nobody did.
func (b *Bridge) rotate(ctx context.Context, key, model string, sleep func(time.Duration) bool,
	attempt func(lease) (done bool, err error)) *refusal {
	tried := map[string]bool{}
	attempts, switches := 0, 0
	unanswered := false // an attempt failed without a real limit (classOther, classTransient)
	for attempts < maxAttempts {
		if switches > 0 && !sleep(backoff(switches)) {
			return nil
		}
		l, err := b.pick(ctx, key, tried)
		if err != nil {
			var out *allOutError
			if errors.As(err, &out) && unanswered {
				// Our own attempts found no limit: let the caller retry
				// rather than end its turn as out of quota.
				return serverRefusal("Google did not answer. Try again.")
			}
			return pickRefusal(ctx, err)
		}
		for replays := 0; ; replays++ {
			attempts++
			done, err := attempt(l)
			if done || ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, errEmptyStream) && replays < maxEmptyReplays && attempts < maxAttempts {
				continue
			}
			b.report(l, key, err)
			switch class, _ := classify(err); class {
			case classContextLength:
				return &refusal{http.StatusBadRequest, "invalid_request_error", "context_length_exceeded", "context_length_exceeded",
					"The conversation is too long for " + model + ".", 0}
			case classInvalid:
				return &refusal{http.StatusBadRequest, "invalid_request_error", "invalid_request_error", "server_error",
					"Google refused the request as invalid.", 0}
			case classOther, classTransient:
				unanswered = true
			}
			break
		}
		tried[l.id] = true
		switches++
	}
	return serverRefusal("Google did not answer. Try again.")
}

// backoff is full jitter: a random wait up to base·2^(n-1), capped.
func backoff(n int) time.Duration {
	ceil := backoffCap
	if n < 6 {
		ceil = min(backoffCap, backoffBase<<(n-1))
	}
	return time.Duration(mrand.Int64N(int64(ceil) + 1))
}

// sleep waits d, keeping the client alive meanwhile. It returns false when
// the client went away.
func (rr *responseRun) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			return true
		case <-rr.timer.C:
			rr.keepAlive()
		case <-rr.ctx.Done():
			return false
		}
	}
}

// pickRefusal maps a pick error to its refusal; nil when the client left.
func pickRefusal(ctx context.Context, err error) *refusal {
	var out *allOutError
	switch {
	case errors.As(err, &out):
		var resets int64
		if !out.Until.IsZero() {
			resets = out.Until.Unix()
		}
		return &refusal{http.StatusTooManyRequests, "usage_limit_reached", "usage_limit_reached", "insufficient_quota", out.Error(), resets}
	case errors.Is(err, errClosed):
		return &refusal{http.StatusServiceUnavailable, "server_error", "server_error", "server_error", "The bridge is shutting down.", 0}
	case ctx.Err() != nil:
		return nil
	}
	return serverRefusal("Google did not answer. Try again.")
}

// refuse ends the request before any output: an HTTP error, or, once the
// stream has started (a keep-alive went out), response.failed with
// streamCode.
func (rr *responseRun) refuse(status int, typ, code, streamCode, msg string, resetsAt int64) {
	if rr.committed {
		rr.failed(streamCode, msg)
		return
	}
	writeError(rr.w, status, typ, code, msg, resetsAt)
}

type upEvent struct {
	c   chunk
	end bool
	err error
}

// readUpstream posts one generate request and forwards its chunks, then one
// end event with the error that ended the stream (nil at a clean end).
func (b *Bridge) readUpstream(ctx context.Context, token string, body []byte, out chan<- upEvent) {
	send := func(ev upEvent) bool {
		select {
		case out <- ev:
			return true
		case <-ctx.Done():
			return false
		}
	}
	resp, err := b.cloud.stream(ctx, token, body, "text/event-stream")
	if err != nil {
		send(upEvent{end: true, err: err})
		return
	}
	defer resp.Body.Close()
	err = readChunks(resp.Body, maxTextEvent, func(c chunk) error {
		if !send(upEvent{c: c}) {
			return ctx.Err()
		}
		return nil
	})
	send(upEvent{end: true, err: err})
}

// meaningful is a chunk with text, a thought, a call or a finish reason.
func meaningful(c chunk) bool {
	if c.FinishReason != "" {
		return true
	}
	for _, p := range c.Parts {
		if p.Text != "" || p.Thought || p.Call != nil {
			return true
		}
	}
	return false
}

// attempt runs one upstream call on l. done is true when the response was
// answered (or the client left); otherwise err is why the attempt gave
// nothing to send (errEmptyStream for an empty stream).
func (rr *responseRun) attempt(l lease) (done bool, err error) {
	ctx, cancel := context.WithCancel(rr.ctx)
	events := make(chan upEvent)
	finished := make(chan struct{})
	body := buildEnvelope(rr.gr, rr.model, l.project, &rr.st)
	go func() {
		defer close(finished)
		rr.b.readUpstream(ctx, l.token, body, events)
	}()
	defer func() {
		cancel()
		<-finished
		if rr.sawResponse != "" {
			rr.b.sessions.setLastResponse(rr.conv, rr.wire, rr.sawResponse)
		}
	}()
	rr.usage, rr.finish, rr.sawResponse = usage{}, "", ""
	started := false
	// The keep-alive hides a silent Google from Codex's idle timeout, so the
	// attempt keeps its own: a stall before output moves on to the next
	// account, one after output fails the response.
	stall := time.NewTimer(rr.b.firstChunkLimit())
	defer stall.Stop()
	for {
		select {
		case <-rr.ctx.Done():
			return true, nil
		case <-rr.timer.C:
			rr.keepAlive()
		case <-stall.C:
			switch {
			case !started:
				return false, errStalled
			case rr.finish != "":
				rr.end(l, nil) // the answer is complete; only the stream's end is missing
			default:
				rr.failAfterStart(l, errStalled)
			}
			return true, nil
		case ev := <-events:
			rr.timer.Reset(rr.every)
			if ev.end {
				if !started {
					if ev.err == nil {
						ev.err = errEmptyStream
					}
					return false, ev.err
				}
				rr.end(l, ev.err)
				return true, nil
			}
			c := ev.c
			if c.ResponseID != "" {
				rr.sawResponse = c.ResponseID
			}
			if c.Err != nil {
				switch {
				case !started:
					return false, c.Err
				case rr.finish != "":
					continue // the answer is complete; the end event follows
				}
				rr.failAfterStart(l, c.Err)
				return true, nil
			}
			if c.Usage != nil {
				rr.usage = *c.Usage
			}
			if !started {
				if !meaningful(c) {
					continue
				}
				started = true
				rr.commit()
			}
			stall.Reset(rr.b.chunkIdleLimit())
			rr.chunk(c)
		}
	}
}

// end finishes a started stream at its end: completed or incomplete with a
// finish reason, failed without one.
func (rr *responseRun) end(l lease, readErr error) {
	if rr.finish == "" {
		if readErr == nil {
			readErr = errTruncated
		}
		rr.failAfterStart(l, readErr)
		return
	}
	rr.closeOpen(nil)
	if msg := abnormalFinish(rr.finish); msg != "" && !rr.answered() {
		// No answer to show: Codex retries a server_error rather than end
		// the turn empty, and the account gets no credit for it.
		rr.b.report(l, rr.model, errAbnormalFinish)
		rr.failed("server_error", msg)
		return
	}
	rr.b.report(l, rr.model, nil)
	resp := rr.object("completed")
	typ := "response.completed"
	if rr.finish == "MAX_TOKENS" {
		typ = "response.incomplete"
		resp["status"] = "incomplete"
		resp["incomplete_details"] = map[string]any{"reason": "max_output_tokens"}
	}
	resp["usage"] = usageObject(rr.usage)
	rr.emit(typ, map[string]any{"response": resp})
}

// errAbnormalFinish is an answer Google ended with nothing to show. It cools
// nothing (classOther).
var errAbnormalFinish = errors.New("cloud code: answer ended without output")

// abnormalFinish is the failure message for a finish reason that is not a
// normal end, or "" for STOP and MAX_TOKENS.
func abnormalFinish(reason string) string {
	switch reason {
	case "STOP", "MAX_TOKENS":
		return ""
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII":
		return "Google blocked this answer."
	}
	return "Google ended the answer early." // MALFORMED_FUNCTION_CALL, UNEXPECTED_TOOL_CALL, OTHER, unknown
}

// answered reports whether a message or call item went out; a reasoning item
// alone is no answer.
func (rr *responseRun) answered() bool {
	for _, it := range rr.items {
		if it["type"] != "reasoning" {
			return true
		}
	}
	return false
}

// failAfterStart reports err and ends the stream with response.failed.
func (rr *responseRun) failAfterStart(l lease, err error) {
	rr.b.report(l, rr.model, err)
	code, msg := rr.streamFailure(err)
	rr.failed(code, msg)
}

// streamFailure maps an error after the stream started to Codex's codes.
func (rr *responseRun) streamFailure(err error) (code, msg string) {
	switch class, _ := classify(err); class {
	case classQuota, classRateLimit, classBareLimit:
		if until, ok := rr.b.WaitUntil(rr.model); ok {
			return "insufficient_quota", (&allOutError{Model: rr.model, Until: until}).Error()
		}
		return "rate_limit_exceeded", "Google limited this account. Try again in 1s."
	case classContextLength:
		return "context_length_exceeded", "The conversation is too long for " + rr.model + "."
	}
	if errors.Is(err, errStalled) {
		return "server_error", "Google stopped answering."
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return "server_error", "Google ended the answer early."
	}
	return "server_error", "Google ended the answer with an error."
}

func usageObject(u usage) map[string]any {
	out := u.Candidates + u.Thoughts
	return map[string]any{
		"input_tokens":          u.Prompt,
		"input_tokens_details":  map[string]any{"cached_tokens": u.Cached},
		"output_tokens":         out,
		"output_tokens_details": map[string]any{"reasoning_tokens": u.Thoughts},
		"total_tokens":          u.Prompt + out,
	}
}

// object is the response object of the lifecycle events.
func (rr *responseRun) object(status string) map[string]any {
	output := make([]any, len(rr.items))
	for i, it := range rr.items {
		output[i] = it
	}
	return map[string]any{
		"id": rr.id, "object": "response", "created_at": rr.created, "model": rr.model,
		"status": status, "output": output, "usage": nil,
	}
}

func (rr *responseRun) failed(code, msg string) {
	resp := rr.object("failed")
	resp["error"] = map[string]any{"code": code, "message": msg}
	rr.emit("response.failed", map[string]any{"response": resp})
}

// commit starts the stream: headers, response.created, response.in_progress.
func (rr *responseRun) commit() {
	if rr.committed {
		return
	}
	rr.committed = true
	h := rr.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	rr.w.WriteHeader(http.StatusOK)
	rr.emit("response.created", map[string]any{"response": rr.object("in_progress")})
	rr.emit("response.in_progress", map[string]any{"response": rr.object("in_progress")})
}

// keepAlive runs when no upstream bytes came for a while: it starts the
// stream, or repeats response.in_progress, so Codex's idle timeout does not
// fire during long thinking.
func (rr *responseRun) keepAlive() {
	if rr.committed {
		rr.emit("response.in_progress", map[string]any{"response": rr.object("in_progress")})
	} else {
		rr.commit()
	}
	rr.timer.Reset(rr.every)
}

// emit writes one event with its type and sequence number, and flushes.
func (rr *responseRun) emit(typ string, payload map[string]any) {
	payload["type"] = typ
	payload["sequence_number"] = rr.seq
	rr.seq++
	data, _ := json.Marshal(payload)
	_, _ = fmt.Fprintf(rr.w, "event: %s\ndata: %s\n\n", typ, data)
	if rr.flusher != nil {
		rr.flusher.Flush()
	}
}

// chunk turns one upstream chunk into output events.
func (rr *responseRun) chunk(c chunk) {
	if c.FinishReason != "" {
		rr.finish = c.FinishReason
	}
	for i := 0; i < len(c.Parts); i++ {
		p := c.Parts[i]
		switch {
		case p.Call != nil:
			j := i
			for j < len(c.Parts) && c.Parts[j].Call != nil {
				j++
			}
			rr.calls(c.Parts[i:j])
			i = j - 1
		case p.Thought:
			rr.thought(p)
		case p.Text != "":
			rr.text(p.Text)
		}
	}
}

func (rr *responseRun) thought(p part) {
	if rr.msg != nil {
		rr.closeMessage()
	}
	if rr.rs == nil {
		rr.rs = &openItem{id: "rs_" + randHex(6), index: rr.next}
		rr.next++
		rr.emit("response.output_item.added", map[string]any{"output_index": rr.rs.index,
			"item": map[string]any{"id": rr.rs.id, "type": "reasoning", "summary": []any{}}})
		rr.emit("response.reasoning_summary_part.added", map[string]any{"item_id": rr.rs.id, "output_index": rr.rs.index,
			"summary_index": 0, "part": map[string]any{"type": "summary_text", "text": ""}})
	}
	if rr.rs.sig == "" {
		rr.rs.sig = p.Signature
	}
	if p.Text != "" {
		rr.rs.text.WriteString(p.Text)
		rr.emit("response.reasoning_summary_text.delta", map[string]any{"item_id": rr.rs.id, "output_index": rr.rs.index,
			"summary_index": 0, "delta": p.Text})
	}
}

func (rr *responseRun) text(s string) {
	if rr.rs != nil {
		rr.closeReasoning(nil)
	}
	if rr.msg == nil {
		rr.msg = &openItem{id: "msg_" + randHex(6), index: rr.next}
		rr.next++
		rr.emit("response.output_item.added", map[string]any{"output_index": rr.msg.index,
			"item": map[string]any{"id": rr.msg.id, "type": "message", "role": "assistant", "status": "in_progress", "content": []any{}}})
	}
	rr.msg.text.WriteString(s)
	rr.emit("response.output_text.delta", map[string]any{"item_id": rr.msg.id, "output_index": rr.msg.index,
		"content_index": 0, "delta": s})
}

// done records a finished item and sends its output_item.done.
func (rr *responseRun) done(index int, item map[string]any) {
	rr.items = append(rr.items, item)
	rr.emit("response.output_item.done", map[string]any{"output_index": index, "item": item})
}

// closeReasoning ends the open reasoning item. Its encrypted_content carries
// the thought signature and the signatures of the calls that follow it.
func (rr *responseRun) closeReasoning(callSigs map[string]string) {
	rs := rr.rs
	rr.rs = nil
	summary := []any{}
	if rs.text.Len() > 0 {
		summary = append(summary, map[string]any{"type": "summary_text", "text": rs.text.String()})
	}
	item := map[string]any{"id": rs.id, "type": "reasoning", "summary": summary}
	if rs.sig != "" || len(callSigs) > 0 {
		item["encrypted_content"] = encodeSignatures(rs.sig, callSigs)
	}
	rr.done(rs.index, item)
}

func (rr *responseRun) closeMessage() {
	m := rr.msg
	rr.msg = nil
	rr.done(m.index, map[string]any{"id": m.id, "type": "message", "role": "assistant", "status": "completed",
		"content": []any{map[string]any{"type": "output_text", "text": m.text.String(), "annotations": []any{}}}})
}

// closeOpen ends whichever item is open.
func (rr *responseRun) closeOpen(callSigs map[string]string) {
	if rr.rs != nil {
		rr.closeReasoning(callSigs)
	}
	if rr.msg != nil {
		rr.closeMessage()
	}
}

// callID keeps Google's id when it is new in this response, else makes one.
func (rr *responseRun) callID(google string) string {
	id := google
	if id == "" || rr.callIDs[id] {
		id = "call_" + randHex(12)
	}
	rr.callIDs[id] = true
	return id
}

// calls emits a run of function calls. Their signatures ride on the
// reasoning item before them: the open one, or an empty-summary one made for
// them when none is open.
func (rr *responseRun) calls(ps []part) {
	ids := make([]string, len(ps))
	sigs := map[string]string{}
	for i, p := range ps {
		ids[i] = rr.callID(p.Call.ID)
		if p.Signature != "" {
			sigs[ids[i]] = p.Signature
		}
	}
	if rr.rs == nil && len(sigs) > 0 {
		rr.closeOpen(nil)
		rr.rs = &openItem{id: "rs_" + randHex(6), index: rr.next}
		rr.next++
		rr.emit("response.output_item.added", map[string]any{"output_index": rr.rs.index,
			"item": map[string]any{"id": rr.rs.id, "type": "reasoning", "summary": []any{}}})
	}
	rr.closeOpen(sigs)
	for i, p := range ps {
		rr.emitCall(p.Call, ids[i])
	}
}

func (rr *responseRun) emitCall(fc *functionCall, callID string) {
	id, index := "fc_"+randHex(6), rr.next
	rr.next++
	base := func(status string) map[string]any {
		m := map[string]any{"id": id, "call_id": callID, "name": fc.Name, "status": status}
		if ns := rr.meta.namespace[fc.Name]; ns != "" {
			m["namespace"] = ns
		}
		return m
	}
	if rr.meta.custom[fc.Name] {
		input, ok := fc.Args["input"].(string)
		if !ok && len(fc.Args) > 0 {
			b, _ := json.Marshal(fc.Args)
			input = string(b)
		}
		added, item := base("in_progress"), base("completed")
		added["type"], item["type"] = "custom_tool_call", "custom_tool_call"
		added["input"], item["input"] = "", input
		rr.emit("response.output_item.added", map[string]any{"output_index": index, "item": added})
		rr.emit("response.custom_tool_call_input.delta", map[string]any{"item_id": id, "output_index": index, "delta": input})
		rr.done(index, item)
		return
	}
	args := "{}"
	if len(fc.Args) > 0 {
		b, _ := json.Marshal(fc.Args)
		args = string(b)
	}
	added, item := base("in_progress"), base("completed")
	added["type"], item["type"] = "function_call", "function_call"
	added["arguments"], item["arguments"] = "", args
	rr.emit("response.output_item.added", map[string]any{"output_index": index, "item": added})
	rr.emit("response.function_call_arguments.delta", map[string]any{"item_id": id, "output_index": index, "delta": args})
	rr.done(index, item)
}
