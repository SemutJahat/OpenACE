package agbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// responsesRequest is the part of a Codex Responses request the bridge
// reads. Unknown fields are ignored and fields of the wrong type are left
// empty.
type responsesRequest struct {
	Model, Instructions, PromptCacheKey string
	Input                               []json.RawMessage
	Tools                               []json.RawMessage
	Stream                              bool
}

func (r *responsesRequest) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*r = responsesRequest{}
	// Errors are ignored on purpose: a field of the wrong type stays empty.
	_ = json.Unmarshal(m["model"], &r.Model)
	_ = json.Unmarshal(m["instructions"], &r.Instructions)
	_ = json.Unmarshal(m["prompt_cache_key"], &r.PromptCacheKey)
	_ = json.Unmarshal(m["stream"], &r.Stream)
	_ = json.Unmarshal(m["tools"], &r.Tools)
	var text string
	if json.Unmarshal(m["input"], &text) == nil {
		item, _ := json.Marshal(map[string]any{"type": "message", "role": "user", "content": text})
		r.Input = []json.RawMessage{item}
	} else {
		_ = json.Unmarshal(m["input"], &r.Input)
	}
	return nil
}

// toolMeta remembers what the reply needs to rebuild Codex's call items:
// which declared names are custom (freeform) tools, and the namespace of a
// flattened namespace tool.
type toolMeta struct {
	custom    map[string]bool
	namespace map[string]string
}

// geminiRequest is the Gemini payload inside the Cloud Code envelope.
type geminiRequest struct {
	Contents          []content        `json:"contents"`
	SystemInstruction *content         `json:"systemInstruction,omitempty"`
	Tools             []map[string]any `json:"tools,omitempty"`
	ToolConfig        map[string]any   `json:"toolConfig,omitempty"`
}

type content struct {
	Role  string           `json:"role,omitempty"`
	Parts []map[string]any `json:"parts"`
}

const (
	skipSignature = "skip_thought_signature_validator"
	noOutput      = "(no output)"
)

var errNoInput = errors.New("request has no input")

// identityWords rewrites the client names in Codex's base instructions:
// Cloud Code answers 429 RESOURCE_EXHAUSTED to a system instruction that
// names the Codex CLI or OpenAI. Case-sensitive, so CODEX_HOME and ~/.codex
// paths stay as they are.
var identityWords = strings.NewReplacer(
	"the Codex CLI", "the CLI",
	". Codex CLI", ". The CLI",
	"Codex CLI", "the CLI",
	"Codex", "the agent",
	"OpenAI", "its maintainers",
	"ChatGPT", "the assistant",
	"GPT", "the model",
)

// neutralIdentity is system text without the client names Google refuses.
func neutralIdentity(s string) string { return identityWords.Replace(s) }

// translate turns a Codex Responses request into the Gemini payload for the
// logical model id. It knows nothing of accounts or HTTP.
func translate(req responsesRequest, logical string) (geminiRequest, toolMeta, error) {
	t := &translator{claude: isClaude(logical), bypass: geminiThreePlus(logical)}
	if strings.TrimSpace(req.Instructions) != "" {
		t.system = append(t.system, req.Instructions)
	}
	for _, raw := range req.Input {
		t.item(raw)
	}
	t.closeModel()
	t.flushOutputs()
	if len(t.contents) == 0 {
		return geminiRequest{}, toolMeta{}, errNoInput
	}
	g := geminiRequest{Contents: t.contents}
	if len(t.system) > 0 {
		g.SystemInstruction = &content{Role: "user", Parts: []map[string]any{{"text": neutralIdentity(strings.Join(t.system, "\n\n"))}}}
	}
	decls, meta := declareTools(req.Tools)
	if len(decls) > 0 {
		g.Tools = []map[string]any{{"functionDeclarations": decls}}
	}
	if t.claude {
		g.ToolConfig = map[string]any{"functionCallingConfig": map[string]any{"mode": "VALIDATED"}}
	}
	return g, meta, nil
}

// inputItem is one Codex input item, read leniently.
type inputItem struct {
	Type             string          `json:"type"`
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content"`
	ID               string          `json:"id"`
	CallID           string          `json:"call_id"`
	Name             string          `json:"name"`
	Arguments        json.RawMessage `json:"arguments"`
	Input            string          `json:"input"`
	Output           json.RawMessage `json:"output"`
	EncryptedContent string          `json:"encrypted_content"`
	Summary          []struct {
		Text string `json:"text"`
	} `json:"summary"`
}

// decodeLenient fills v from raw, ignoring fields of the wrong type; it
// fails only on malformed JSON or a non-object.
func decodeLenient(raw json.RawMessage, v any) bool {
	err := json.Unmarshal(raw, v)
	var te *json.UnmarshalTypeError
	return err == nil || (errors.As(err, &te) && bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")))
}

type pendingCall struct{ id, name string }

type callOutput struct {
	response map[string]any
	images   []map[string]any
}

type pendingThought struct {
	text, sig string
	calls     map[string]string
}

// translator walks the input items. Consecutive calls (and assistant text)
// share one open model turn; their outputs are gathered and written as one
// user turn in call order when the next turn starts. The walk's structure
// (call id map, grouping consecutive calls) is adapted from
// gemini-stealth-bridge (MIT).
type translator struct {
	claude, bypass bool
	contents       []content
	system         []string
	model          *content          // open model turn
	callSigs       map[string]string // call signatures for the open model turn
	batch          []pendingCall     // calls awaiting outputs
	outputs        map[string]callOutput
	thought        *pendingThought // from the last reasoning item
}

func (t *translator) item(raw json.RawMessage) {
	var it inputItem
	if !decodeLenient(raw, &it) {
		return
	}
	callID := it.CallID
	if callID == "" {
		callID = it.ID
	}
	switch it.Type {
	case "message":
		t.message(it)
	case "": // an easy input message carries only role and content
		if it.Role != "" {
			t.message(it)
		}
	case "function_call":
		t.addCall(callID, it.Name, parseArgs(it.Arguments))
	case "custom_tool_call":
		t.addCall(callID, it.Name, map[string]any{"input": it.Input})
	case "function_call_output", "custom_tool_call_output":
		t.addOutput(it.CallID, parseOutput(it.Output))
	case "reasoning":
		t.reasoning(it)
	}
}

// reasoning handles a reasoning item. Only a bridge blob counts: unsigned
// thoughts are dropped on every route, so an item without one leaves nothing
// to replay. Inside an open model turn (its calls have no outputs yet, since
// an output closes the turn) the item belongs to that turn: its thought joins
// it and its call signatures apply to the calls that follow. Otherwise it
// waits for the next model turn.
func (t *translator) reasoning(it inputItem) {
	sig, calls, ok := decodeSignatures(it.EncryptedContent)
	var th *pendingThought
	if ok {
		var texts []string
		for _, s := range it.Summary {
			if s.Text != "" {
				texts = append(texts, s.Text)
			}
		}
		th = &pendingThought{text: strings.Join(texts, "\n"), sig: sig, calls: calls}
	}
	if t.model != nil {
		if th != nil {
			t.addThought(th)
		}
		return
	}
	t.flushOutputs()
	t.thought = th
}

// addThought puts a signed thought into the open model turn and keeps its
// call signatures for the calls that follow. A blob may carry call
// signatures only; a thought part needs its own.
func (t *translator) addThought(th *pendingThought) {
	if len(th.calls) > 0 {
		if t.callSigs == nil {
			t.callSigs = map[string]string{}
		}
		for id, s := range th.calls {
			t.callSigs[id] = s
		}
	}
	if th.sig != "" {
		t.model.Parts = append(t.model.Parts, map[string]any{"text": th.text, "thought": true, "thoughtSignature": th.sig})
	}
}

func (t *translator) message(it inputItem) {
	parts := parseContent(it.Content)
	switch it.Role {
	case "developer", "system":
		for _, p := range parts {
			if p.Text != "" {
				t.system = append(t.system, p.Text)
			}
		}
	case "assistant", "model":
		var out []map[string]any
		for _, p := range parts {
			if p.Text != "" {
				out = append(out, map[string]any{"text": p.Text})
			}
		}
		if len(out) == 0 {
			return
		}
		t.openModel()
		t.model.Parts = append(t.model.Parts, out...)
	case "user", "":
		t.closeModel()
		t.flushOutputs()
		t.thought = nil
		var out []map[string]any
		for _, p := range parts {
			if p.Text != "" {
				out = append(out, map[string]any{"text": p.Text})
			} else if img := imagePart(p.imageURL()); img != nil {
				out = append(out, img)
			}
		}
		t.contents = append(t.contents, withParts(content{Role: "user", Parts: out}))
	}
}

func (t *translator) openModel() {
	if t.model != nil {
		return
	}
	t.flushOutputs()
	t.model = &content{Role: "model"}
	t.callSigs = nil
	th := t.thought
	t.thought = nil
	if th != nil {
		t.addThought(th)
	}
}

func (t *translator) addCall(id, name string, args map[string]any) {
	t.openModel()
	call := map[string]any{"name": name, "args": args}
	if id != "" {
		call["id"] = id
	}
	part := map[string]any{"functionCall": call}
	if sig := t.callSigs[id]; sig != "" && id != "" {
		part["thoughtSignature"] = sig
	}
	t.model.Parts = append(t.model.Parts, part)
	t.batch = append(t.batch, pendingCall{id: id, name: name})
}

func (t *translator) addOutput(id string, out callOutput) {
	t.closeModel()
	for _, c := range t.batch {
		if c.id != "" && c.id == id {
			if t.outputs == nil {
				t.outputs = map[string]callOutput{}
			}
			t.outputs[id] = out
			return
		}
	}
	// An output with no call in the current batch is dropped.
}

// closeModel ends the open model turn. On Gemini 3+ an unsigned first call
// gets the skip signature.
func (t *translator) closeModel() {
	if t.model == nil {
		return
	}
	if t.bypass {
		for _, p := range t.model.Parts {
			if _, ok := p["functionCall"]; !ok {
				continue
			}
			if s, _ := p["thoughtSignature"].(string); s == "" {
				p["thoughtSignature"] = skipSignature
			}
			break
		}
	}
	t.contents = append(t.contents, withParts(*t.model))
	t.model = nil
	t.callSigs = nil
}

// flushOutputs writes the outputs of the last batch of calls as one user
// turn, in call order; images of array outputs follow the responses.
func (t *translator) flushOutputs() {
	if len(t.batch) == 0 {
		return
	}
	var parts, images []map[string]any
	for _, c := range t.batch {
		out, ok := t.outputs[c.id]
		if !ok || c.id == "" {
			out = callOutput{response: map[string]any{"content": noOutput}}
		}
		resp := map[string]any{"name": c.name, "response": out.response}
		if c.id != "" {
			resp["id"] = c.id
		}
		parts = append(parts, map[string]any{"functionResponse": resp})
		images = append(images, out.images...)
	}
	t.contents = append(t.contents, content{Role: "user", Parts: append(parts, images...)})
	t.batch, t.outputs = nil, nil
}

func withParts(c content) content {
	if len(c.Parts) == 0 {
		c.Parts = []map[string]any{{"text": ""}}
	}
	return c
}

// contentPart is one entry of a message content or output array.
type contentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	ImageURL json.RawMessage `json:"image_url"`
}

// imageURL accepts image_url as a string or as {"url": ...}.
func (p contentPart) imageURL() string {
	var s string
	if json.Unmarshal(p.ImageURL, &s) == nil {
		return s
	}
	var o struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(p.ImageURL, &o)
	return o.URL
}

// parseContent reads a content value: a plain string or an array of parts.
func parseContent(raw json.RawMessage) []contentPart {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []contentPart{{Type: "input_text", Text: s}}
	}
	var items []json.RawMessage
	_ = json.Unmarshal(raw, &items)
	var out []contentPart
	for _, it := range items {
		var p contentPart
		if decodeLenient(it, &p) {
			out = append(out, p)
		}
	}
	return out
}

// imagePart turns a data URL into inlineData and an http(s) URL into
// fileData; anything else gives nil.
func imagePart(u string) map[string]any {
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		meta, data, ok := strings.Cut(rest, ",")
		fields := strings.Split(meta, ";")
		if !ok || fields[0] == "" || fields[len(fields)-1] != "base64" || data == "" {
			return nil
		}
		return map[string]any{"inlineData": map[string]any{"mimeType": fields[0], "data": data}}
	}
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return map[string]any{"fileData": map[string]any{"fileUri": u}}
	}
	return nil
}

// jsonObject returns s parsed as a JSON object, or nil.
func jsonObject(s string) map[string]any {
	if !strings.HasPrefix(strings.TrimSpace(s), "{") {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) != nil {
		return nil
	}
	return m
}

// parseArgs reads function_call arguments: a JSON string (as Codex sends)
// or an object. A string that is not a JSON object becomes {"content": s}.
func parseArgs(raw json.RawMessage) map[string]any {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return map[string]any{}
		}
		if m := jsonObject(s); m != nil {
			return m
		}
		return map[string]any{"content": s}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil && m != nil {
		return m
	}
	return map[string]any{}
}

// parseOutput reads a call output: a string (a JSON object string is used
// as is), an array of input_text/input_image items, or an object.
func parseOutput(raw json.RawMessage) callOutput {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if m := jsonObject(s); m != nil {
			return callOutput{response: m}
		}
		return callOutput{response: map[string]any{"content": s}}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil && m != nil {
		return callOutput{response: m}
	}
	var out callOutput
	var texts []string
	for _, p := range parseContent(raw) {
		if p.Text != "" {
			texts = append(texts, p.Text)
		} else if img := imagePart(p.imageURL()); img != nil {
			out.images = append(out.images, img)
		}
	}
	out.response = map[string]any{"content": strings.Join(texts, "\n")}
	return out
}

// toolDef is one Codex tool entry, read leniently.
type toolDef struct {
	Type        string            `json:"type"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Parameters  map[string]any    `json:"parameters"`
	Tools       []json.RawMessage `json:"tools"`
	Format      struct {
		Syntax     string `json:"syntax"`
		Definition string `json:"definition"`
	} `json:"format"`
}

var customParameters = map[string]any{
	"type":       "object",
	"properties": map[string]any{"input": map[string]any{"type": "string"}},
	"required":   []any{"input"},
}

// declareTools turns Codex tools into Gemini function declarations:
// function as is (schema cleaned), custom as one string "input", namespace
// flattened. Other types are skipped.
func declareTools(raws []json.RawMessage) ([]map[string]any, toolMeta) {
	meta := toolMeta{custom: map[string]bool{}, namespace: map[string]string{}}
	var decls []map[string]any
	var add func(raw json.RawMessage, ns string)
	add = func(raw json.RawMessage, ns string) {
		var d toolDef
		if !decodeLenient(raw, &d) {
			return
		}
		if d.Type == "namespace" {
			if ns == "" && d.Name != "" {
				for _, sub := range d.Tools {
					add(sub, d.Name)
				}
			}
			return
		}
		if d.Name == "" || (d.Type != "function" && d.Type != "custom") {
			return
		}
		decl := map[string]any{"name": d.Name, "description": d.Description}
		if d.Type == "custom" {
			decl["description"] = customDescription(d)
			decl["parameters"] = cleanSchema(customParameters)
			meta.custom[d.Name] = true
		} else if d.Parameters != nil {
			decl["parameters"] = cleanSchema(d.Parameters)
		}
		if ns != "" {
			meta.namespace[d.Name] = ns
		}
		decls = append(decls, decl)
	}
	for _, raw := range raws {
		add(raw, "")
	}
	return decls, meta
}

// customDescription carries a freeform tool's grammar into its description,
// since Cloud Code has no grammar-constrained decoding.
func customDescription(d toolDef) string {
	if d.Format.Definition == "" {
		return d.Description
	}
	head := "Input format:\n"
	if d.Format.Syntax != "" {
		head = "Input format (" + d.Format.Syntax + "):\n"
	}
	if d.Description == "" {
		return head + d.Format.Definition
	}
	return d.Description + "\n\n" + head + d.Format.Definition
}

// sigPrefix starts the opaque blob the bridge puts in a reasoning item's
// encrypted_content; Codex echoes it back on the next turn.
const sigPrefix = "agb1:"

type sigBlob struct {
	Thought string            `json:"t,omitempty"`
	Calls   map[string]string `json:"c,omitempty"`
}

// encodeSignatures packs a thought signature and call signatures (by call
// id) into one blob: "agb1:" + base64url(JSON).
func encodeSignatures(thought string, calls map[string]string) string {
	b, _ := json.Marshal(sigBlob{Thought: thought, Calls: calls})
	return sigPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// decodeSignatures unpacks a blob made by encodeSignatures.
func decodeSignatures(s string) (thought string, calls map[string]string, ok bool) {
	rest, found := strings.CutPrefix(s, sigPrefix)
	if !found || rest == "" {
		return "", nil, false
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(rest, "="))
	if err != nil {
		return "", nil, false
	}
	var blob sigBlob
	if json.Unmarshal(b, &blob) != nil {
		return "", nil, false
	}
	return blob.Thought, blob.Calls, true
}

// conversationKey keys per-conversation session state: prompt_cache_key,
// or else the sha256 of the first user text.
func conversationKey(req responsesRequest) string {
	if req.PromptCacheKey != "" {
		return req.PromptCacheKey
	}
	sum := sha256.Sum256([]byte(firstUserText(req.Input)))
	return hex.EncodeToString(sum[:])
}

// firstUserText is the first non-empty text part of a user message.
func firstUserText(input []json.RawMessage) string {
	for _, raw := range input {
		var it inputItem
		if !decodeLenient(raw, &it) || (it.Type != "message" && it.Type != "") || (it.Role != "user" && it.Role != "") {
			continue
		}
		for _, p := range parseContent(it.Content) {
			if p.Text != "" {
				return p.Text
			}
		}
	}
	return ""
}
