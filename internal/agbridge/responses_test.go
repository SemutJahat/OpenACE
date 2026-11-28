package agbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// agFixture is the pool fixture plus a fake streamGenerateContent that plays
// scripted answers per account (by access token), in order.
type agFixture struct {
	*poolFixture
	mu      sync.Mutex
	scripts map[string][]http.HandlerFunc
	calls   map[string]int
	bodies  []map[string]any
	headers []http.Header
}

func newAgFixture(t *testing.T, accts ...*fakeAccount) *agFixture {
	t.Helper()
	f := &agFixture{poolFixture: newPoolFixture(t, accts...), scripts: map[string][]http.HandlerFunc{}, calls: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1internal:streamGenerateContent" {
			f.serve(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		f.calls[tok]++
		f.bodies = append(f.bodies, body)
		f.headers = append(f.headers, r.Header.Clone())
		var h http.HandlerFunc
		if q := f.scripts[tok]; len(q) > 0 {
			h, f.scripts[tok] = q[0], q[1:]
		}
		f.mu.Unlock()
		if h == nil {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":{"code":500,"message":"no script","status":"INTERNAL"}}`)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	f.opts.cloudBase = srv.URL
	f.opts.tokenURL = srv.URL + "/token"
	f.opts.manifestURL = srv.URL + "/manifest"
	return f
}

func (f *agFixture) script(a *fakeAccount, hs ...http.HandlerFunc) {
	f.mu.Lock()
	f.scripts[a.access] = append(f.scripts[a.access], hs...)
	f.mu.Unlock()
}

func (f *agFixture) callsOf(a *fakeAccount) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[a.access]
}

// sse answers 200 with the frames as SSE data events.
func sse(frames ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, fr := range frames {
			fmt.Fprintf(w, "data: %s\n\n", strings.ReplaceAll(fr, "\n", " "))
			w.(http.Flusher).Flush()
		}
	}
}

func httpErr(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

func frame(parts string, extra string) string {
	s := `{"response":{"candidates":[{"content":{"role":"model","parts":[` + parts + `]}` + extra + `}],"responseId":"resp-up-1"}}`
	return s
}

const (
	usageJSONFrame = `,"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"thoughtsTokenCount":2,"cachedContentTokenCount":3,"totalTokenCount":17}`
	userInput      = `[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi there"}]}]`
)

func finishFrame(parts, reason string) string {
	return `{"response":{"candidates":[{"content":{"role":"model","parts":[` + parts + `]},"finishReason":"` + reason + `"}]` +
		usageJSONFrame + `,"responseId":"resp-up-1"}}`
}

func reqBody(model, tools string) string {
	if tools == "" {
		tools = "[]"
	}
	return `{"model":"` + model + `","stream":true,"store":false,"prompt_cache_key":"conv-1","input":` + userInput + `,"tools":` + tools + `}`
}

func post(br *Bridge, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/bridge/v1/responses", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+br.Key())
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	br.Handler().ServeHTTP(w, r)
	return w
}

type sseEvent struct {
	typ  string
	data map[string]any
}

// parseSSE splits the stream into events and checks the framing: an event
// line naming the type, a data line carrying the same type and an
// increasing sequence_number.
func parseSSE(t *testing.T, body string) []sseEvent {
	t.Helper()
	var out []sseEvent
	seq := -1.0
	for _, block := range strings.Split(strings.TrimSpace(body), "\n\n") {
		if block == "" {
			continue
		}
		var ev sseEvent
		var data string
		for _, line := range strings.Split(block, "\n") {
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				ev.typ = v
			} else if v, ok := strings.CutPrefix(line, "data: "); ok {
				data = v
			} else {
				t.Fatalf("unexpected line %q", line)
			}
		}
		if err := json.Unmarshal([]byte(data), &ev.data); err != nil {
			t.Fatalf("bad data %q: %v", data, err)
		}
		if ev.data["type"] != ev.typ {
			t.Fatalf("event %q carries type %v", ev.typ, ev.data["type"])
		}
		n, _ := ev.data["sequence_number"].(float64)
		if n <= seq {
			t.Fatalf("sequence_number %v after %v", n, seq)
		}
		seq = n
		out = append(out, ev)
	}
	return out
}

func types(evs []sseEvent) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.typ
	}
	return out
}

func find(evs []sseEvent, typ string) []sseEvent {
	var out []sseEvent
	for _, e := range evs {
		if e.typ == typ {
			out = append(out, e)
		}
	}
	return out
}

// doneItems is every output_item.done item, in order.
func doneItems(evs []sseEvent) []map[string]any {
	var out []map[string]any
	for _, e := range find(evs, "response.output_item.done") {
		out = append(out, e.data["item"].(map[string]any))
	}
	return out
}

func jget(v any, path ...string) any {
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[p]
	}
	return v
}

func errorBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	e, _ := body["error"].(map[string]any)
	if e == nil {
		t.Fatalf("no error object: %s", w.Body.String())
	}
	return e
}

const neon = "gemini-4-neon"

func oneAccount(t *testing.T) (*agFixture, *Bridge, *fakeAccount) {
	f := newAgFixture(t, acctA())
	a := f.accts["rt-a"]
	id := f.seed(a, "free-tier")
	return f, f.start(id), a
}

func TestResponsesTextStream(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(frame(`{"text":"Hel"}`, ""), finishFrame(`{"text":"lo"}`, "STOP")))
	w := post(br, reqBody(neon, ""))
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status %d headers %v", w.Code, w.Header())
	}
	evs := parseSSE(t, w.Body.String())
	want := []string{"response.created", "response.in_progress", "response.output_item.added",
		"response.output_text.delta", "response.output_text.delta", "response.output_item.done", "response.completed"}
	if got := types(evs); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("events\n got %v\nwant %v", got, want)
	}
	created := evs[0].data["response"].(map[string]any)
	id, _ := created["id"].(string)
	if !strings.HasPrefix(id, "resp_") || len(id) != len("resp_")+16 || created["model"] != neon || created["status"] != "in_progress" {
		t.Errorf("created: %v", created)
	}
	if jget(evs[2].data, "item", "type") != "message" {
		t.Errorf("added: %v", evs[2].data)
	}
	if evs[3].data["delta"] != "Hel" || evs[4].data["delta"] != "lo" {
		t.Errorf("deltas: %v %v", evs[3].data, evs[4].data)
	}
	item := evs[5].data["item"].(map[string]any)
	msgID, _ := item["id"].(string)
	if !strings.HasPrefix(msgID, "msg_") || len(msgID) != len("msg_")+12 || item["role"] != "assistant" || item["status"] != "completed" ||
		jget(item["content"].([]any)[0], "text") != "Hello" {
		t.Errorf("done item: %v", item)
	}
	resp := evs[6].data["response"].(map[string]any)
	if resp["id"] != id || resp["status"] != "completed" || len(resp["output"].([]any)) != 1 {
		t.Errorf("completed: %v", resp)
	}
	u := resp["usage"].(map[string]any)
	if u["input_tokens"] != 10.0 || u["output_tokens"] != 7.0 || u["total_tokens"] != 17.0 ||
		jget(u, "input_tokens_details", "cached_tokens") != 3.0 || jget(u, "output_tokens_details", "reasoning_tokens") != 2.0 {
		t.Errorf("usage: %v", u)
	}
	if lu := accountByID(t, br, accountID(a.email)).LastUsed; lu == nil {
		t.Error("success not reported")
	}
}

func TestResponsesEnvelope(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(finishFrame(`{"text":"one"}`, "STOP")), sse(finishFrame(`{"text":"two"}`, "STOP")))
	for i := 0; i < 2; i++ {
		if w := post(br, reqBody(neon, "")); w.Code != 200 {
			t.Fatalf("request %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	f.mu.Lock()
	bodies, hdrs := f.bodies, f.headers
	f.mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("upstream calls: %d", len(bodies))
	}
	b := bodies[0]
	if b["model"] != wireModel(neon) || b["requestType"] != "agent" || b["userAgent"] != "antigravity" || b["project"] != "p-a@x" {
		t.Errorf("envelope: model=%v type=%v ua=%v project=%v", b["model"], b["requestType"], b["userAgent"], b["project"])
	}
	rid, _ := b["requestId"].(string)
	parts := strings.Split(rid, "/")
	if len(parts) != 5 || parts[0] != "agent" || parts[4] != "2" || len(parts[1]) != 36 || len(parts[3]) != 36 {
		t.Errorf("requestId %q", rid)
	}
	labels := jget(b, "request", "labels").(map[string]any)
	if labels["used_claude"] != "false" || labels["used_claude_conservative"] != "false" || labels["trajectory_id"] != parts[3] ||
		labels["last_step_index"] != "1" {
		t.Errorf("labels: %v", labels)
	}
	if _, ok := labels["last_execution_id"]; ok {
		t.Errorf("first turn has last_execution_id: %v", labels)
	}
	sid, _ := jget(b, "request", "sessionId").(string)
	if !strings.HasPrefix(sid, "-") || len(sid) < 2 {
		t.Errorf("sessionId %q", sid)
	}
	gc := jget(b, "request", "generationConfig").(map[string]any)
	if jget(gc, "thinkingConfig", "includeThoughts") != true || jget(gc, "thinkingConfig", "thinkingBudget") != 10000.0 ||
		gc["maxOutputTokens"] != float64(outputCap(wireModel(neon))) {
		t.Errorf("generationConfig: %v", gc)
	}
	if jget(b, "request", "contents") == nil {
		t.Error("no contents")
	}
	if ua := hdrs[0].Get("User-Agent"); !strings.HasPrefix(ua, "antigravity/hub/") {
		t.Errorf("UA %q", ua)
	}

	// The second turn of the conversation continues the session.
	b2 := bodies[1]
	l2 := jget(b2, "request", "labels").(map[string]any)
	if l2["last_execution_id"] != "resp-up-1" || l2["last_step_index"] != "2" || l2["trajectory_id"] != parts[3] ||
		jget(b2, "request", "sessionId") != sid {
		t.Errorf("second turn: labels %v sessionId %v", l2, jget(b2, "request", "sessionId"))
	}
	if p2 := strings.Split(b2["requestId"].(string), "/"); p2[1] != parts[1] || p2[4] != "3" {
		t.Errorf("second requestId %v", b2["requestId"])
	}
}

func TestResponsesFunctionAndCustomCalls(t *testing.T) {
	f, br, a := oneAccount(t)
	tools := `[{"type":"function","name":"exec_command","parameters":{"type":"object","properties":{"cmd":{"type":"string"}}}},
		{"type":"custom","name":"apply_patch","description":"Patch files."},
		{"type":"namespace","name":"mcp__fs","tools":[{"type":"function","name":"read","parameters":{"type":"object"}}]}]`
	f.script(a, sse(finishFrame(`{"functionCall":{"name":"exec_command","args":{"cmd":"ls"}}},
		{"functionCall":{"name":"apply_patch","args":{"input":"*** Begin Patch"}}},
		{"functionCall":{"name":"read","args":{}}}`, "STOP")))
	w := post(br, reqBody(neon, tools))
	evs := parseSSE(t, w.Body.String())
	items := doneItems(evs)
	if len(items) != 3 {
		t.Fatalf("items: %v", items)
	}
	fc, ct, ns := items[0], items[1], items[2]
	if fc["type"] != "function_call" || fc["name"] != "exec_command" || fc["arguments"] != `{"cmd":"ls"}` || fc["status"] != "completed" {
		t.Errorf("function_call: %v", fc)
	}
	if ct["type"] != "custom_tool_call" || ct["name"] != "apply_patch" || ct["input"] != "*** Begin Patch" {
		t.Errorf("custom_tool_call: %v", ct)
	}
	if ns["type"] != "function_call" || ns["namespace"] != "mcp__fs" || ns["arguments"] != "{}" {
		t.Errorf("namespaced call: %v", ns)
	}
	seen := map[string]bool{}
	for _, it := range items {
		cid, _ := it["call_id"].(string)
		id, _ := it["id"].(string)
		if cid == "" || seen[cid] || !strings.HasPrefix(id, "fc_") || len(id) != len("fc_")+12 {
			t.Errorf("ids: call_id %q id %q", cid, id)
		}
		seen[cid] = true
	}
	if d := find(evs, "response.function_call_arguments.delta"); len(d) != 2 || d[0].data["delta"] != `{"cmd":"ls"}` {
		t.Errorf("argument deltas: %v", d)
	}
	if d := find(evs, "response.custom_tool_call_input.delta"); len(d) != 1 || d[0].data["delta"] != "*** Begin Patch" {
		t.Errorf("input deltas: %v", d)
	}
	// Each item: added, delta, done; output_index unique and increasing.
	var idx []float64
	for _, e := range find(evs, "response.output_item.added") {
		idx = append(idx, e.data["output_index"].(float64))
	}
	if len(idx) != 3 || idx[0] != 0 || idx[1] != 1 || idx[2] != 2 {
		t.Errorf("output indexes %v", idx)
	}
	resp := find(evs, "response.completed")[0].data["response"].(map[string]any)
	if len(resp["output"].([]any)) != 3 {
		t.Errorf("completed output: %v", resp["output"])
	}
}

func TestResponsesReasoningCarriesSignatures(t *testing.T) {
	f, br, a := oneAccount(t)
	tools := `[{"type":"function","name":"exec_command","parameters":{"type":"object"}}]`
	f.script(a, sse(
		frame(`{"text":"Let me look.","thought":true,"thoughtSignature":"T"}`, ""),
		finishFrame(`{"functionCall":{"name":"exec_command","args":{"cmd":"ls"}},"thoughtSignature":"S1"}`, "STOP")))
	evs := parseSSE(t, post(br, reqBody(neon, tools)).Body.String())
	items := doneItems(evs)
	if len(items) != 2 || items[0]["type"] != "reasoning" || items[1]["type"] != "function_call" {
		t.Fatalf("items: %v", items)
	}
	rs := items[0]
	if id, _ := rs["id"].(string); !strings.HasPrefix(id, "rs_") || len(id) != len("rs_")+12 {
		t.Errorf("reasoning id %q", id)
	}
	if jget(rs["summary"].([]any)[0], "text") != "Let me look." {
		t.Errorf("summary: %v", rs["summary"])
	}
	callID := items[1]["call_id"].(string)
	blob, _ := rs["encrypted_content"].(string)
	th, calls, ok := decodeSignatures(blob)
	if !ok || th != "T" || len(calls) != 1 || calls[callID] != "S1" {
		t.Fatalf("blob %q decodes to %q %v %v", blob, th, calls, ok)
	}
	if blob != encodeSignatures("T", map[string]string{callID: "S1"}) {
		t.Errorf("blob is not encodeSignatures' shape: %q", blob)
	}
	if find(evs, "response.reasoning_summary_part.added") == nil || find(evs, "response.reasoning_summary_text.delta")[0].data["delta"] != "Let me look." {
		t.Errorf("reasoning events: %v", types(evs))
	}
}

func TestResponsesSignedCallWithoutThought(t *testing.T) {
	f, br, a := oneAccount(t)
	tools := `[{"type":"function","name":"exec_command","parameters":{"type":"object"}}]`
	f.script(a, sse(
		frame(`{"text":"Checking."}`, ""),
		finishFrame(`{"functionCall":{"id":"g-1","name":"exec_command","args":{}},"thoughtSignature":"S1"}`, "STOP")))
	items := doneItems(parseSSE(t, post(br, reqBody(neon, tools)).Body.String()))
	if len(items) != 3 || items[0]["type"] != "message" || items[1]["type"] != "reasoning" || items[2]["type"] != "function_call" {
		t.Fatalf("items: %v", items)
	}
	if items[2]["call_id"] != "g-1" {
		t.Errorf("Google's call id not kept: %v", items[2])
	}
	if s := items[1]["summary"].([]any); len(s) != 0 {
		t.Errorf("carrier summary: %v", s)
	}
	th, calls, ok := decodeSignatures(items[1]["encrypted_content"].(string))
	if !ok || th != "" || calls["g-1"] != "S1" {
		t.Errorf("carrier blob: %q %v %v", th, calls, ok)
	}
}

func TestResponsesMaxTokensIncomplete(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(finishFrame(`{"text":"partial"}`, "MAX_TOKENS")))
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	last := evs[len(evs)-1]
	if last.typ != "response.incomplete" || jget(last.data, "response", "incomplete_details", "reason") != "max_output_tokens" ||
		jget(last.data, "response", "status") != "incomplete" {
		t.Fatalf("last event: %v", last)
	}
}

const quota429Body = `{"error":{"code":429,"message":"You have reached the quota for this model.","status":"RESOURCE_EXHAUSTED",
	"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"QUOTA_EXHAUSTED","metadata":{"quotaResetDelay":"3h"}}]}}`

func twoAccounts(t *testing.T) (*agFixture, *Bridge, *fakeAccount, *fakeAccount) {
	f := newAgFixture(t, acctA(), acctB())
	a, b := f.accts["rt-a"], f.accts["rt-b"]
	ida, idb := f.seed(a, "free-tier"), f.seed(b, "free-tier")
	return f, f.start(ida, idb), a, b
}

func TestResponsesRotatesBeforeFirstByte(t *testing.T) {
	f, br, a, b := twoAccounts(t)
	f.script(a, httpErr(429, quota429Body))
	f.script(b, sse(finishFrame(`{"text":"from b"}`, "STOP")))
	w := post(br, reqBody(neon, ""))
	evs := parseSSE(t, w.Body.String())
	if w.Code != 200 || len(find(evs, "response.created")) != 1 || len(find(evs, "response.completed")) != 1 {
		t.Fatalf("stream: %d %v", w.Code, types(evs))
	}
	if items := doneItems(evs); len(items) != 1 || jget(items[0]["content"].([]any)[0], "text") != "from b" {
		t.Errorf("items: %v", items)
	}
	if f.callsOf(a) != 1 || f.callsOf(b) != 1 {
		t.Errorf("calls a=%d b=%d", f.callsOf(a), f.callsOf(b))
	}
	if l := mustPick(t, br, neon, nil); l.id != accountID(b.email) {
		t.Errorf("a not excluded: picked %s", l.id)
	}
}

func TestResponsesFailsAfterFirstByte(t *testing.T) {
	f, br, a, b := twoAccounts(t)
	f.script(a, sse(frame(`{"text":"Hel"}`, ""), `{"error":{"code":503}}`))
	f.script(b, sse(finishFrame(`{"text":"from b"}`, "STOP")))
	w := post(br, reqBody(neon, ""))
	evs := parseSSE(t, w.Body.String())
	if len(find(evs, "response.output_text.delta")) != 1 {
		t.Fatalf("events: %v", types(evs))
	}
	last := evs[len(evs)-1]
	if last.typ != "response.failed" || jget(last.data, "response", "error", "code") != "server_error" ||
		jget(last.data, "response", "status") != "failed" || jget(last.data, "response", "id") != jget(evs[0].data, "response", "id") {
		t.Fatalf("last: %v", last)
	}
	if len(find(evs, "response.created")) != 1 || len(find(evs, "error")) != 0 {
		t.Errorf("events: %v", types(evs))
	}
	if f.callsOf(b) != 0 {
		t.Errorf("b was called %d times", f.callsOf(b))
	}
}

func TestResponsesAllOut429(t *testing.T) {
	f, br, _, _ := twoAccounts(t)
	br.report(mustPick(t, br, neon, nil), neon, quotaErr(40*time.Minute))
	br.report(mustPick(t, br, neon, nil), neon, quotaErr(2*time.Hour))
	w := post(br, reqBody(neon, ""))
	if w.Code != 429 || w.Header().Get("Retry-After") != "" {
		t.Fatalf("status %d Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	e := errorBody(t, w)
	if e["type"] != "usage_limit_reached" || e["code"] != "usage_limit_reached" ||
		e["resets_at"] != float64(f.clock.now().Add(40*time.Minute).Unix()) {
		t.Fatalf("error: %v", e)
	}
	if m, _ := e["message"].(string); !strings.HasPrefix(m, "Every Google account that can use "+neon+" is resting until ") {
		t.Errorf("message %q", m)
	}
	if n := len(f.bodies); n != 0 {
		t.Errorf("upstream called %d times", n)
	}
}

func TestResponsesAllOutNoResetTime(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, httpErr(401, `{"error":{"code":401,"message":"bad token","status":"UNAUTHENTICATED"}}`))
	w := post(br, reqBody(neon, ""))
	if w.Code != 429 || w.Header().Get("Retry-After") != "" {
		t.Fatalf("status %d Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	e := errorBody(t, w)
	if _, has := e["resets_at"]; has || e["code"] != "usage_limit_reached" || e["message"] != "No Google account can use "+neon+" right now." {
		t.Fatalf("error: %v", e)
	}
}

func TestResponsesUnknownModel400(t *testing.T) {
	_, br, _ := oneAccount(t)
	w := post(br, reqBody("gemini-9-nope", ""))
	e := errorBody(t, w)
	if w.Code != 400 || e["code"] != "model_not_found" || e["message"] != "No Google account can use gemini-9-nope." {
		t.Fatalf("%d %v", w.Code, e)
	}
}

// unknownList is one account whose model list could not be read.
func unknownList(t *testing.T) (*agFixture, *Bridge, *fakeAccount) {
	f := newAgFixture(t, acctA())
	a := f.accts["rt-a"]
	a.models = "not json"
	f.opts.modelRetryFirst = time.Hour
	br := f.start(f.seed(a, "free-tier"))
	if len(br.Models()) != 0 {
		t.Fatalf("models known: %v", br.Models())
	}
	return f, br, a
}

// While an account's model list is unknown, pick decides (as WaitUntil
// assumes): the request is not refused as model_not_found.
func TestResponsesUnknownModelListStillServes(t *testing.T) {
	f, br, a := unknownList(t)
	f.script(a, sse(finishFrame(`{"text":"ok"}`, "STOP")))
	w := post(br, reqBody(neon, ""))
	evs := parseSSE(t, w.Body.String())
	if w.Code != 200 || len(find(evs, "response.completed")) != 1 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestResponsesEmptyInput400(t *testing.T) {
	_, br, _ := oneAccount(t)
	for _, body := range []string{`{"model":"gemini-4-neon","input":[]}`, `{"model":"gemini-4-neon"}`, `not json`} {
		w := post(br, body)
		if e := errorBody(t, w); w.Code != 400 || e["type"] != "invalid_request_error" || e["code"] != "invalid_request_error" {
			t.Errorf("%s: %d %v", body, w.Code, e)
		}
	}
}

func TestResponsesContextTooLong(t *testing.T) {
	f, br, a, b := twoAccounts(t)
	f.script(a, httpErr(400, `{"error":{"code":400,"message":"The input token count exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}`))
	w := post(br, reqBody(neon, ""))
	if e := errorBody(t, w); w.Code != 400 || e["code"] != "context_length_exceeded" || e["type"] != "invalid_request_error" {
		t.Fatalf("%d %v", w.Code, e)
	}
	if f.callsOf(b) != 0 {
		t.Errorf("b tried %d times", f.callsOf(b))
	}
}

func TestResponsesEmptyStreamReplayed(t *testing.T) {
	f, br, a, b := twoAccounts(t)
	f.script(a, sse(), sse(finishFrame(`{"text":"second"}`, "STOP")))
	w := post(br, reqBody(neon, ""))
	evs := parseSSE(t, w.Body.String())
	if items := doneItems(evs); len(items) != 1 || jget(items[0]["content"].([]any)[0], "text") != "second" {
		t.Fatalf("items: %v (%v)", items, types(evs))
	}
	if f.callsOf(a) != 2 || f.callsOf(b) != 0 {
		t.Errorf("calls a=%d b=%d", f.callsOf(a), f.callsOf(b))
	}
}

func TestResponsesEmptyStreamGivesUpAfterTwoReplays(t *testing.T) {
	f, br, a, b := twoAccounts(t)
	f.script(a, sse(), sse(`{"response":{"responseId":"x"}}`), sse())
	f.script(b, sse(finishFrame(`{"text":"from b"}`, "STOP")))
	w := post(br, reqBody(neon, ""))
	if items := doneItems(parseSSE(t, w.Body.String())); len(items) != 1 {
		t.Fatalf("items: %v", items)
	}
	if f.callsOf(a) != 3 || f.callsOf(b) != 1 {
		t.Errorf("calls a=%d b=%d", f.callsOf(a), f.callsOf(b))
	}
}

func TestResponsesNoFinishFails(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(frame(`{"text":"cut"}`, "")))
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	last := evs[len(evs)-1]
	if last.typ != "response.failed" || jget(last.data, "response", "error", "code") != "server_error" ||
		jget(last.data, "response", "error", "message") != "Google ended the answer early." {
		t.Fatalf("last: %v (%v)", last, types(evs))
	}
	if len(find(evs, "response.completed")) != 0 {
		t.Error("completed after a cut stream")
	}
}

func TestResponsesKeepAlive(t *testing.T) {
	f := newAgFixture(t, acctA())
	a := f.accts["rt-a"]
	id := f.seed(a, "free-tier")
	f.opts.inProgressEvery = 20 * time.Millisecond
	br := f.start(id)
	f.script(a, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(180 * time.Millisecond) // about 9 ticks for the 3 wanted, so -race does not flake
		sse(finishFrame(`{"text":"late"}`, "STOP"))(w, r)
	})
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	n := 0
	for _, e := range evs {
		if e.typ == "response.output_text.delta" {
			break
		}
		if e.typ == "response.in_progress" {
			n++
		}
	}
	if n < 3 || len(find(evs, "response.created")) != 1 || len(find(evs, "response.completed")) != 1 {
		t.Fatalf("in_progress before the first delta: %d (%v)", n, types(evs))
	}
}

func TestResponsesNoSecretsInStream(t *testing.T) {
	sec := &fakeAccount{email: "s@x", refresh: "RT-SECRET-456", access: "AT-SECRET-123", models: modelsJSON("gemini-4-neon-high")}
	f := newAgFixture(t, sec)
	br := f.start(f.seed(sec, "free-tier"))
	f.script(sec, sse(frame(`{"text":"thinking","thought":true,"thoughtSignature":"T"}`, ""), finishFrame(`{"text":"ok"}`, "STOP")),
		sse(frame(`{"text":"x"}`, ""), `{"error":{"code":503,"message":"boom"}}`))
	out := post(br, reqBody(neon, "")).Body.String() + post(br, reqBody(neon, "")).Body.String() + post(br, reqBody(neon, "")).Body.String()
	for _, s := range []string{sec.access, sec.refresh, br.Key()} {
		if strings.Contains(out, s) {
			t.Fatalf("stream carries a secret %q", s)
		}
	}
}

func TestResponsesClosedBridge503(t *testing.T) {
	_, br, _ := oneAccount(t)
	br.Close()
	w := post(br, reqBody(neon, ""))
	if e := errorBody(t, w); w.Code != 503 || e["code"] != "server_error" {
		t.Fatalf("%d %v", w.Code, e)
	}
}

func TestPickPassesErrClosed(t *testing.T) {
	f, br, _ := oneAccount(t)
	br.Close()
	f.clock.advance(2 * time.Hour) // the access token is stale, so pick needs a refresh
	_, err := br.pick(context.Background(), neon, nil)
	if !errors.Is(err, errClosed) {
		t.Fatalf("pick after Close: %v", err)
	}
}

func TestSessionStore(t *testing.T) {
	var s sessionStore
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	st := s.begin("c", "w1", "hello", now)
	if st.step != 2 || st.agentID == "" || st.trajectoryID == "" || !strings.HasPrefix(st.sessionID, "-") {
		t.Fatalf("first: %+v", st)
	}
	s.setLastResponse("c", "w1", "r1")
	st2 := s.begin("c", "w1", "hello", now.Add(time.Minute))
	if st2.step != 3 || st2.trajectoryID != st.trajectoryID || st2.lastResponseID != "r1" || st2.sessionID != st.sessionID {
		t.Fatalf("second: %+v", st2)
	}
	// Another model in the conversation resets the first model's state.
	s.begin("c", "w2", "hello", now.Add(2*time.Minute))
	if st3 := s.begin("c", "w1", "hello", now.Add(3*time.Minute)); st3.step != 2 || st3.trajectoryID == st.trajectoryID {
		t.Fatalf("after a model switch: %+v", st3)
	}
	// Idle for over 30 minutes starts again.
	if st4 := s.begin("c", "w1", "hello", now.Add(40*time.Minute)); st4.step != 2 {
		t.Fatalf("after idle: %+v", st4)
	}
	// At most 256 entries.
	for i := 0; i < 300; i++ {
		s.begin(fmt.Sprintf("k%d", i), "w", "x", now.Add(41*time.Minute+time.Duration(i)*time.Second))
	}
	if n := len(s.m); n != sessionMax {
		t.Fatalf("entries: %d", n)
	}
	if got := sessionIDFor("12345"); got != "-12345" {
		t.Errorf("integer seed: %q", got)
	}
}

const notFoundBody = `{"error":{"code":404,"message":"Requested entity was not found.","status":"NOT_FOUND"}}`

// A request whose own attempts failed without a real limit answers 502, so
// Codex retries instead of ending the turn as out of quota.
func TestResponsesOwnFailuresGive502(t *testing.T) {
	check := func(t *testing.T, w *httptest.ResponseRecorder) {
		t.Helper()
		e := errorBody(t, w)
		if w.Code != 502 || e["type"] != "server_error" || e["code"] != "server_error" || e["message"] != "Google did not answer. Try again." {
			t.Fatalf("%d %v", w.Code, e)
		}
	}
	t.Run("both 404", func(t *testing.T) {
		f, br, a, b := twoAccounts(t)
		f.script(a, httpErr(404, notFoundBody))
		f.script(b, httpErr(404, notFoundBody))
		check(t, post(br, reqBody(neon, "")))
		if f.callsOf(a) != 1 || f.callsOf(b) != 1 {
			t.Errorf("calls a=%d b=%d", f.callsOf(a), f.callsOf(b))
		}
	})
	t.Run("three empty streams", func(t *testing.T) {
		f, br, a := oneAccount(t)
		f.script(a, sse(), sse(), sse())
		check(t, post(br, reqBody(neon, "")))
		if f.callsOf(a) != 3 {
			t.Errorf("calls a=%d", f.callsOf(a))
		}
	})
	t.Run("cooled plus 404", func(t *testing.T) {
		f, br, a, b := twoAccounts(t)
		br.report(mustPick(t, br, neon, nil), neon, quotaErr(40*time.Minute)) // a rests 40 min
		f.script(b, httpErr(404, notFoundBody))
		check(t, post(br, reqBody(neon, "")))
		if f.callsOf(a) != 0 || f.callsOf(b) != 1 {
			t.Errorf("calls a=%d b=%d", f.callsOf(a), f.callsOf(b))
		}
	})
}

// stalled answers 200, sends the frames and then nothing until the client
// gives up.
func stalled(frames ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, fr := range frames {
			fmt.Fprintf(w, "data: %s\n\n", fr)
		}
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}
}

// twoAccountsWith is twoAccounts with test hooks set before Start.
func twoAccountsWith(t *testing.T, set func(*Options)) (*agFixture, *Bridge, *fakeAccount, *fakeAccount) {
	f := newAgFixture(t, acctA(), acctB())
	set(&f.opts)
	a, b := f.accts["rt-a"], f.accts["rt-b"]
	ida, idb := f.seed(a, "free-tier"), f.seed(b, "free-tier")
	return f, f.start(ida, idb), a, b
}

func shortLimits(o *Options) {
	o.firstChunkLimit = 150 * time.Millisecond
	o.chunkIdleLimit = 150 * time.Millisecond
}

func TestResponsesStallBeforeOutputRotates(t *testing.T) {
	f, br, a, b := twoAccountsWith(t, shortLimits)
	f.script(a, stalled(`{"response":{"responseId":"x"}}`))
	f.script(b, sse(finishFrame(`{"text":"from b"}`, "STOP")))
	start := time.Now()
	w := post(br, reqBody(neon, ""))
	evs := parseSSE(t, w.Body.String())
	if w.Code != 200 || len(find(evs, "response.completed")) != 1 {
		t.Fatalf("stream: %d %v", w.Code, types(evs))
	}
	if items := doneItems(evs); len(items) != 1 || jget(items[0]["content"].([]any)[0], "text") != "from b" {
		t.Errorf("items: %v", items)
	}
	if f.callsOf(a) != 1 || f.callsOf(b) != 1 {
		t.Errorf("calls a=%d b=%d", f.callsOf(a), f.callsOf(b))
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	if l := mustPick(t, br, neon, nil); l.id != accountID(b.email) {
		t.Errorf("a not set aside: picked %s", l.id)
	}
}

func TestResponsesStallAfterOutputFails(t *testing.T) {
	f, br, a, b := twoAccountsWith(t, shortLimits)
	f.script(a, stalled(frame(`{"text":"Hel"}`, "")))
	f.script(b, sse(finishFrame(`{"text":"from b"}`, "STOP")))
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	last := evs[len(evs)-1]
	if last.typ != "response.failed" || jget(last.data, "response", "error", "code") != "server_error" ||
		jget(last.data, "response", "error", "message") != "Google stopped answering." {
		t.Fatalf("last: %v (%v)", last, types(evs))
	}
	if len(find(evs, "response.output_text.delta")) != 1 || f.callsOf(b) != 0 {
		t.Errorf("events %v, b calls %d", types(evs), f.callsOf(b))
	}
}

// An abnormal finish with no answer fails, so Codex retries, and does not
// count as the account's success.
func TestResponsesAbnormalFinishWithoutOutputFails(t *testing.T) {
	for _, tc := range []struct{ reason, parts, msg string }{
		{"MALFORMED_FUNCTION_CALL", ``, "Google ended the answer early."},
		{"OTHER", ``, "Google ended the answer early."},
		{"SAFETY", ``, "Google blocked this answer."},
		{"RECITATION", `{"text":"hmm","thought":true}`, "Google blocked this answer."},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			f, br, a := oneAccount(t)
			f.script(a, sse(finishFrame(tc.parts, tc.reason)))
			evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
			last := evs[len(evs)-1]
			if last.typ != "response.failed" || jget(last.data, "response", "error", "code") != "server_error" ||
				jget(last.data, "response", "error", "message") != tc.msg {
				t.Fatalf("last: %v (%v)", last, types(evs))
			}
			if got := br.Accounts()[0].LastUsed; got != nil {
				t.Errorf("counted as a success: last used %v", got)
			}
		})
	}
	// With an answer, the finish reason does not matter.
	f, br, a := oneAccount(t)
	f.script(a, sse(finishFrame(`{"text":"partial"}`, "SAFETY")))
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	if last := evs[len(evs)-1]; last.typ != "response.completed" {
		t.Fatalf("with output: %v", types(evs))
	}
}

// A stall after the finish reason only misses the stream's end: completed.
func TestResponsesStallAfterFinishCompletes(t *testing.T) {
	f, br, a, _ := twoAccountsWith(t, shortLimits)
	f.script(a, stalled(finishFrame(`{"text":"done"}`, "STOP")))
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	if last := evs[len(evs)-1]; last.typ != "response.completed" {
		t.Fatalf("events: %v", types(evs))
	}
}

// The idle limit is between chunks, not for the whole answer.
func TestResponsesSlowStreamNotStalled(t *testing.T) {
	f, br, a, _ := twoAccountsWith(t, shortLimits)
	f.script(a, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 5; i++ {
			fmt.Fprintf(w, "data: %s\n\n", frame(`{"text":"x"}`, ""))
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		fmt.Fprintf(w, "data: %s\n\n", finishFrame(`{"text":"y"}`, "STOP"))
	})
	evs := parseSSE(t, post(br, reqBody(neon, "")).Body.String())
	if len(find(evs, "response.completed")) != 1 || len(find(evs, "response.output_text.delta")) != 6 {
		t.Fatalf("events: %v", types(evs))
	}
}
