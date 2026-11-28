package agbridge

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func reqOf(t *testing.T, s string) responsesRequest {
	t.Helper()
	var r responsesRequest
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		t.Fatalf("parse request: %v", err)
	}
	return r
}

func mustTranslate(t *testing.T, req responsesRequest, logical string) (geminiRequest, toolMeta) {
	t.Helper()
	g, meta, err := translate(req, logical)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	return g, meta
}

func sameJSON(t *testing.T, label string, got any, want string) {
	t.Helper()
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: bad want: %v", label, err)
	}
	if !reflect.DeepEqual(normJSON(t, got), w) {
		gb, _ := json.Marshal(got)
		t.Errorf("%s\n got %s\nwant %s", label, gb, want)
	}
}

// allowedSchemaKeys is Gemini's schema key allowlist (notes §7).
var allowedSchemaKeys = map[string]bool{
	"type": true, "format": true, "title": true, "description": true, "nullable": true,
	"enum": true, "const": true, "maxItems": true, "minItems": true, "properties": true,
	"required": true, "propertyOrdering": true, "minProperties": true, "maxProperties": true,
	"items": true, "anyOf": true, "oneOf": true,
}

func checkAllowedKeys(t *testing.T, path string, s map[string]any) {
	t.Helper()
	for k, v := range s {
		if !allowedSchemaKeys[k] {
			t.Errorf("%s: key %q not allowed", path, k)
		}
		switch k {
		case "properties":
			props, _ := v.(map[string]any)
			for name, p := range props {
				if pm, ok := p.(map[string]any); ok {
					checkAllowedKeys(t, path+"."+name, pm)
				}
			}
		case "items":
			if im, ok := v.(map[string]any); ok {
				checkAllowedKeys(t, path+"[]", im)
			}
		}
	}
}

func TestTranslateCapturedRequest(t *testing.T) {
	raw, err := os.ReadFile("testdata/codex-request.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Input []struct {
			Type    string `json:"type"`
			Role    string `json:"role"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"input"`
		Tools []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	req := reqOf(t, string(raw))
	g, meta := mustTranslate(t, req, "gemini-4-neon")

	if fixture.Input[0].Role != "developer" {
		t.Fatalf("fixture does not lead with a developer message")
	}
	devText := fixture.Input[0].Content[0].Text
	if g.SystemInstruction == nil || g.SystemInstruction.Role != "user" || len(g.SystemInstruction.Parts) != 1 {
		t.Fatalf("systemInstruction = %+v", g.SystemInstruction)
	}
	sys, _ := g.SystemInstruction.Parts[0]["text"].(string)
	if !strings.HasPrefix(sys, neutralIdentity(devText)) {
		t.Errorf("system text does not start with the developer text")
	}
	for _, w := range []string{"Codex", "OpenAI"} {
		if strings.Contains(sys, w) {
			t.Errorf("system text still names %s", w)
		}
	}
	for _, c := range g.Contents {
		if c.Role != "user" && c.Role != "model" {
			t.Errorf("content role %q", c.Role)
		}
		if len(c.Parts) == 0 {
			t.Errorf("content with no parts")
		}
	}
	if last := g.Contents[len(g.Contents)-1]; last.Role != "user" || last.Parts[0]["text"] != "say ok" {
		t.Errorf("last content = %+v", last)
	}

	if len(g.Tools) != 1 {
		t.Fatalf("tools = %d entries, want one functionDeclarations entry", len(g.Tools))
	}
	decls, _ := g.Tools[0]["functionDeclarations"].([]map[string]any)
	byName := map[string]map[string]any{}
	for _, d := range decls {
		byName[d["name"].(string)] = d
		for k := range d {
			if k != "name" && k != "description" && k != "parameters" {
				t.Errorf("declaration %v has key %q", d["name"], k)
			}
		}
		if p, ok := d["parameters"].(map[string]any); ok {
			checkAllowedKeys(t, d["name"].(string), p)
		}
	}
	// Codex 0.171 with the bridge arguments sends no apply_patch tool at all
	// for an unknown model slug, so the custom branch only runs if a future
	// capture carries one (TestTranslateTools covers custom tools).
	for _, ft := range fixture.Tools {
		switch ft.Type {
		case "function":
			if byName[ft.Name] == nil {
				t.Errorf("function tool %q not declared", ft.Name)
			}
		case "custom":
			d := byName[ft.Name]
			if d == nil {
				t.Fatalf("custom tool %q not declared", ft.Name)
			}
			sameJSON(t, "custom parameters", d["parameters"],
				`{"type":"object","properties":{"input":{"type":"string"}},"required":["input"]}`)
			if !meta.custom[ft.Name] {
				t.Errorf("toolMeta.custom[%q] not set", ft.Name)
			}
		}
	}
	if g.ToolConfig != nil {
		t.Errorf("toolConfig on a Gemini route: %v", g.ToolConfig)
	}
}

func TestTranslateToolRoundTrip(t *testing.T) {
	req := reqOf(t, `{"model":"gemini-2.5-pro","input":[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		{"type":"function_call","call_id":"c1","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"},
		{"type":"function_call_output","call_id":"c1","output":"a\nb"},
		{"type":"custom_tool_call","call_id":"c2","name":"apply_patch","input":"*** Begin Patch"},
		{"type":"custom_tool_call_output","call_id":"c2","output":"Done"}
	]}`)
	g, _ := mustTranslate(t, req, "gemini-2.5-pro")
	sameJSON(t, "contents", g.Contents, `[
		{"role":"user","parts":[{"text":"hi"}]},
		{"role":"model","parts":[{"functionCall":{"name":"exec_command","args":{"cmd":"ls"},"id":"c1"}}]},
		{"role":"user","parts":[{"functionResponse":{"name":"exec_command","response":{"content":"a\nb"},"id":"c1"}}]},
		{"role":"model","parts":[{"functionCall":{"name":"apply_patch","args":{"input":"*** Begin Patch"},"id":"c2"}}]},
		{"role":"user","parts":[{"functionResponse":{"name":"apply_patch","response":{"content":"Done"},"id":"c2"}}]}
	]`)
	if g.SystemInstruction != nil {
		t.Errorf("systemInstruction without system text: %+v", g.SystemInstruction)
	}
}

// Google answers 429 RESOURCE_EXHAUSTED to a system instruction that names
// the Codex CLI or OpenAI (live, 2026-11-28), so those names are rewritten
// in system text only; the conversation is left as written.
func TestTranslateNeutralIdentity(t *testing.T) {
	req := reqOf(t, `{"input":[
		{"type":"message","role":"developer","content":[{"type":"input_text","text":"You are a coding agent running in the Codex CLI, a terminal-based coding assistant. Codex CLI is an open source project led by OpenAI. Unlike ChatGPT or GPT-5, keep CODEX_HOME and ~/.codex as they are."}]},
		{"type":"message","role":"user","content":"Ask Codex about OpenAI."}
	]}`)
	g, _ := mustTranslate(t, req, "gemini-4-neon")
	sameJSON(t, "system", g.SystemInstruction, `{"role":"user","parts":[{"text":"You are a coding agent running in the CLI, a terminal-based coding assistant. The CLI is an open source project led by its maintainers. Unlike the assistant or the model-5, keep CODEX_HOME and ~/.codex as they are."}]}`)
	sameJSON(t, "contents", g.Contents, `[{"role":"user","parts":[{"text":"Ask Codex about OpenAI."}]}]`)
}

func TestTranslateParallelCallsAndSystemText(t *testing.T) {
	req := reqOf(t, `{"instructions":"base","input":[
		{"type":"message","role":"developer","content":[{"type":"input_text","text":"dev"}]},
		{"type":"message","role":"system","content":"sys"},
		{"type":"message","role":"user","content":"go"},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"working"}]},
		{"type":"function_call","call_id":"a","name":"f","arguments":"{}"},
		{"type":"function_call","call_id":"b","name":"g","arguments":"[1]"},
		{"type":"function_call_output","call_id":"b","output":"{\"ok\":true}"},
		{"type":"function_call_output","call_id":"a","output":"A"}
	]}`)
	g, _ := mustTranslate(t, req, "gemini-2.5-pro")
	sameJSON(t, "system", g.SystemInstruction, `{"role":"user","parts":[{"text":"base\n\ndev\n\nsys"}]}`)
	sameJSON(t, "contents", g.Contents, `[
		{"role":"user","parts":[{"text":"go"}]},
		{"role":"model","parts":[
			{"text":"working"},
			{"functionCall":{"name":"f","args":{},"id":"a"}},
			{"functionCall":{"name":"g","args":{"content":"[1]"},"id":"b"}}]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"f","response":{"content":"A"},"id":"a"}},
			{"functionResponse":{"name":"g","response":{"ok":true},"id":"b"}}]}
	]`)
}

func TestTranslateSignatures(t *testing.T) {
	blob := encodeSignatures("T", map[string]string{"c1": "S1"})
	signed := `{"input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"` + blob + `"},
		{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},
		{"type":"function_call","call_id":"c2","name":"f","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"x"},
		{"type":"function_call_output","call_id":"c2","output":"y"}
	]}`
	g, _ := mustTranslate(t, reqOf(t, signed), "gemini-4-neon")
	sameJSON(t, "signed model turn", g.Contents[1], `{"role":"model","parts":[
		{"text":"plan","thought":true,"thoughtSignature":"T"},
		{"functionCall":{"name":"f","args":{},"id":"c1"},"thoughtSignature":"S1"},
		{"functionCall":{"name":"f","args":{},"id":"c2"}}]}`)

	unsigned := `{"input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":null},
		{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},
		{"type":"function_call","call_id":"c2","name":"f","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"x"},
		{"type":"function_call_output","call_id":"c2","output":"y"},
		{"type":"function_call","call_id":"c3","name":"f","arguments":"{}"},
		{"type":"function_call_output","call_id":"c3","output":"z"}
	]}`
	g, _ = mustTranslate(t, reqOf(t, unsigned), "gemini-4-neon")
	sameJSON(t, "gemini unsigned turn", g.Contents[1], `{"role":"model","parts":[
		{"functionCall":{"name":"f","args":{},"id":"c1"},"thoughtSignature":"skip_thought_signature_validator"},
		{"functionCall":{"name":"f","args":{},"id":"c2"}}]}`)
	sameJSON(t, "gemini second turn", g.Contents[3], `{"role":"model","parts":[
		{"functionCall":{"name":"f","args":{},"id":"c3"},"thoughtSignature":"skip_thought_signature_validator"}]}`)
	if g.ToolConfig != nil {
		t.Errorf("toolConfig on Gemini: %v", g.ToolConfig)
	}

	g, _ = mustTranslate(t, reqOf(t, unsigned), "claude-sonnet-4-6")
	sameJSON(t, "claude unsigned turn", g.Contents[1], `{"role":"model","parts":[
		{"functionCall":{"name":"f","args":{},"id":"c1"}},
		{"functionCall":{"name":"f","args":{},"id":"c2"}}]}`)
	sameJSON(t, "claude toolConfig", g.ToolConfig, `{"functionCallingConfig":{"mode":"VALIDATED"}}`)

	// Signed thoughts survive on Claude.
	g, _ = mustTranslate(t, reqOf(t, signed), "claude-sonnet-4-6")
	if g.Contents[1].Parts[0]["thoughtSignature"] != "T" {
		t.Errorf("claude dropped a signed thought: %v", g.Contents[1].Parts[0])
	}

	// Older Gemini gets no bypass and no unsigned thought either.
	g, _ = mustTranslate(t, reqOf(t, unsigned), "gemini-2.5-pro")
	sameJSON(t, "gemini-2.5 unsigned turn", g.Contents[1], `{"role":"model","parts":[
		{"functionCall":{"name":"f","args":{},"id":"c1"}},
		{"functionCall":{"name":"f","args":{},"id":"c2"}}]}`)
}

func TestTranslateOddHistory(t *testing.T) {
	req := reqOf(t, `{"input":[
		{"type":"message","role":"user","content":[]},
		{"type":"message","role":"user","content":[
			{"type":"input_text","text":"look"},
			{"type":"input_image","image_url":"data:image/png;base64,iVBORw0="},
			{"type":"input_image","image_url":"https://example.com/a.png"}]},
		{"type":"local_shell_call","call_id":"x","action":{"type":"exec","command":["ls"]}},
		{"type":"function_call","call_id":"c1","name":"view_image","arguments":"{\"path\":\"a.png\"}"},
		{"type":"function_call","call_id":"c2","name":"exec_command","arguments":"{}"},
		{"type":"function_call","call_id":"c3","name":"exec_command","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":[
			{"type":"input_text","text":"here"},
			{"type":"input_image","image_url":"data:image/jpeg;base64,/9j/4A=="}]},
		{"type":"function_call_output","call_id":"c2","output":"not json {"},
		{"type":"function_call_output","call_id":"zz","output":"orphan"},
		{"type":"message","role":"user","content":"next"}
	]}`)
	g, _ := mustTranslate(t, req, "gemini-2.5-pro")
	sameJSON(t, "contents", g.Contents, `[
		{"role":"user","parts":[{"text":""}]},
		{"role":"user","parts":[
			{"text":"look"},
			{"inlineData":{"mimeType":"image/png","data":"iVBORw0="}},
			{"fileData":{"fileUri":"https://example.com/a.png"}}]},
		{"role":"model","parts":[
			{"functionCall":{"name":"view_image","args":{"path":"a.png"},"id":"c1"}},
			{"functionCall":{"name":"exec_command","args":{},"id":"c2"}},
			{"functionCall":{"name":"exec_command","args":{},"id":"c3"}}]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"view_image","response":{"content":"here"},"id":"c1"}},
			{"functionResponse":{"name":"exec_command","response":{"content":"not json {"},"id":"c2"}},
			{"functionResponse":{"name":"exec_command","response":{"content":"(no output)"},"id":"c3"}},
			{"inlineData":{"mimeType":"image/jpeg","data":"/9j/4A=="}}]},
		{"role":"user","parts":[{"text":"next"}]}
	]`)
}

func TestTranslateEmptyInput(t *testing.T) {
	if _, _, err := translate(reqOf(t, `{"input":[]}`), "gemini-4-neon"); err == nil {
		t.Error("empty input translated without error")
	}
}

func TestTranslateStringInput(t *testing.T) {
	g, _ := mustTranslate(t, reqOf(t, `{"input":"hello"}`), "gemini-4-neon")
	sameJSON(t, "contents", g.Contents, `[{"role":"user","parts":[{"text":"hello"}]}]`)
}

func TestTranslateTools(t *testing.T) {
	req := reqOf(t, `{"input":"hi","tools":[
		{"type":"function","name":"exec_command","description":"Run.","strict":false,
		 "parameters":{"type":"object","properties":{"cmd":{"type":"string"}},"required":["cmd"],"additionalProperties":false}},
		{"type":"custom","name":"apply_patch","description":"Edit files.",
		 "format":{"type":"grammar","syntax":"lark","definition":"start: x"}},
		{"type":"web_search"},
		{"type":"local_shell"}
	]}`)
	g, meta := mustTranslate(t, req, "gemini-4-neon")
	sameJSON(t, "tools", g.Tools, `[{"functionDeclarations":[
		{"name":"exec_command","description":"Run.",
		 "parameters":{"type":"object","properties":{"cmd":{"type":"string"}},"required":["cmd"]}},
		{"name":"apply_patch","description":"Edit files.\n\nInput format (lark):\nstart: x",
		 "parameters":{"type":"object","properties":{"input":{"type":"string"}},"required":["input"]}}
	]}]`)
	if !meta.custom["apply_patch"] || meta.custom["exec_command"] {
		t.Errorf("custom = %v", meta.custom)
	}
}

func TestTranslateNamespace(t *testing.T) {
	req := reqOf(t, `{"input":"hi","tools":[
		{"type":"namespace","name":"mcp__x","tools":[
			{"type":"function","name":"q","description":"Query.","parameters":{"type":"object","properties":{}}}]}
	]}`)
	g, meta := mustTranslate(t, req, "gemini-4-neon")
	sameJSON(t, "tools", g.Tools, `[{"functionDeclarations":[
		{"name":"q","description":"Query.","parameters":{"type":"object","properties":{}}}]}]`)
	if meta.namespace["q"] != "mcp__x" {
		t.Errorf("namespace = %v", meta.namespace)
	}
}

func TestSignatureBlobRoundTrip(t *testing.T) {
	calls := map[string]string{"c1": "S1", "c2": "S2"}
	blob := encodeSignatures("T", calls)
	if !strings.HasPrefix(blob, "agb1:") {
		t.Fatalf("blob %q lacks prefix", blob)
	}
	thought, got, ok := decodeSignatures(blob)
	if !ok || thought != "T" || !reflect.DeepEqual(got, calls) {
		t.Errorf("decode = %q %v %v", thought, got, ok)
	}
	for _, bad := range []string{"garbage", "agb1:test", "agb1:", "agb1:!!!", ""} {
		if _, _, ok := decodeSignatures(bad); ok {
			t.Errorf("decodeSignatures(%q) ok", bad)
		}
	}
}

func TestConversationKey(t *testing.T) {
	withKey := reqOf(t, `{"prompt_cache_key":"thread-1","input":"hi"}`)
	if got := conversationKey(withKey); got != "thread-1" {
		t.Errorf("key = %q", got)
	}
	msgs := func(first string) responsesRequest {
		return reqOf(t, `{"input":[
			{"type":"message","role":"developer","content":"dev"},
			{"type":"message","role":"user","content":[{"type":"input_text","text":"`+first+`"}]},
			{"type":"message","role":"user","content":"later"}]}`)
	}
	a, b, c := conversationKey(msgs("one")), conversationKey(msgs("one")), conversationKey(msgs("two"))
	if a == "" || a != b {
		t.Errorf("same first text gave %q and %q", a, b)
	}
	if a == c {
		t.Errorf("different first text gave the same key %q", a)
	}
}

// A reasoning item between calls of one answer (the bridge emits one before
// each run of signed calls) keeps the model turn open, so every output still
// pairs with its call.
func TestTranslateReasoningBetweenCalls(t *testing.T) {
	r1 := encodeSignatures("T1", map[string]string{"c1": "S1"})
	r2 := encodeSignatures("T2", map[string]string{"c2": "S2"})
	signed := `{"input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"one"}],"encrypted_content":"` + r1 + `"},
		{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"two"}],"encrypted_content":"` + r2 + `"},
		{"type":"function_call","call_id":"c2","name":"f","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"OUT1"},
		{"type":"function_call_output","call_id":"c2","output":"OUT2"}
	]}`
	g, _ := mustTranslate(t, reqOf(t, signed), "gemini-4-neon")
	sameJSON(t, "signed", g.Contents, `[
		{"role":"user","parts":[{"text":"hi"}]},
		{"role":"model","parts":[
			{"text":"one","thought":true,"thoughtSignature":"T1"},
			{"functionCall":{"name":"f","args":{},"id":"c1"},"thoughtSignature":"S1"},
			{"text":"two","thought":true,"thoughtSignature":"T2"},
			{"functionCall":{"name":"f","args":{},"id":"c2"},"thoughtSignature":"S2"}]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"f","response":{"content":"OUT1"},"id":"c1"}},
			{"functionResponse":{"name":"f","response":{"content":"OUT2"},"id":"c2"}}]}
	]`)

	unsigned := `{"input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"loose"}],"encrypted_content":null},
		{"type":"function_call","call_id":"c2","name":"f","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"OUT1"},
		{"type":"function_call_output","call_id":"c2","output":"OUT2"}
	]}`
	g, _ = mustTranslate(t, reqOf(t, unsigned), "gemini-4-neon")
	sameJSON(t, "unsigned", g.Contents, `[
		{"role":"user","parts":[{"text":"hi"}]},
		{"role":"model","parts":[
			{"functionCall":{"name":"f","args":{},"id":"c1"},"thoughtSignature":"skip_thought_signature_validator"},
			{"functionCall":{"name":"f","args":{},"id":"c2"}}]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"f","response":{"content":"OUT1"},"id":"c1"}},
			{"functionResponse":{"name":"f","response":{"content":"OUT2"},"id":"c2"}}]}
	]`)

	// A blob with call signatures only, after a call: still one model turn.
	late := encodeSignatures("", map[string]string{"c2": "S2"})
	lateSig := `{"input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},
		{"type":"reasoning","summary":[],"encrypted_content":"` + late + `"},
		{"type":"function_call","call_id":"c2","name":"f","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"OUT1"},
		{"type":"function_call_output","call_id":"c2","output":"OUT2"}
	]}`
	g, _ = mustTranslate(t, reqOf(t, lateSig), "gemini-4-neon")
	sameJSON(t, "late signature", g.Contents[1:], `[
		{"role":"model","parts":[
			{"functionCall":{"name":"f","args":{},"id":"c1"},"thoughtSignature":"skip_thought_signature_validator"},
			{"functionCall":{"name":"f","args":{},"id":"c2"},"thoughtSignature":"S2"}]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"f","response":{"content":"OUT1"},"id":"c1"}},
			{"functionResponse":{"name":"f","response":{"content":"OUT2"},"id":"c2"}}]}
	]`)
}
