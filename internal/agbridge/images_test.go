package agbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const flashImage = "gemini-3.1-flash-image"

func postImages(br *Bridge, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/bridge/v1/images/generations", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+br.Key())
	w := httptest.NewRecorder()
	br.Handler().ServeHTTP(w, r)
	return w
}

func imageFrame(b64 string) string {
	return frame(`{"inlineData":{"mimeType":"image/png","data":"`+b64+`"}}`, "")
}

// planFrame is the planning answer: one image_gen call carrying prompt.
func planFrame(prompt string) string {
	return finishFrame(`{"functionCall":{"name":"image_gen","args":{"prompt":"`+prompt+`"}}}`, "STOP")
}

// userText is the first user text of an upstream body.
func userText(up map[string]any) any {
	contents, _ := jget(up, "request", "contents").([]any)
	if len(contents) == 0 {
		return nil
	}
	parts, _ := jget(contents[0], "parts").([]any)
	if len(parts) == 0 {
		return nil
	}
	return jget(parts[0], "text")
}

// twoImageAccounts is twoAccountsWith where both accounts list the image
// model (acctB alone does not).
func twoImageAccounts(t *testing.T, set func(*Options)) (*agFixture, *Bridge, *fakeAccount, *fakeAccount) {
	bAcct := acctB()
	bAcct.models = modelsJSON("gemini-4-neon-high", flashImage, "claude-sonnet-4-6")
	f := newAgFixture(t, acctA(), bAcct)
	set(&f.opts)
	a, b := f.accts["rt-a"], f.accts["rt-b"]
	ida, idb := f.seed(a, "free-tier"), f.seed(b, "free-tier")
	return f, f.start(ida, idb), a, b
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return m
}

func TestImagesDefaultModelAndShape(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(planFrame("PLANNED")), sse(imageFrame("QUJD"), imageFrame("REVG")))
	w := postImages(br, `{"prompt":"cat","size":"1080x1920"}`)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	body := decodeBody(t, w)
	data, _ := body["data"].([]any)
	if body["model"] != "gemini-4-neon" || body["created"] == nil || len(data) != 2 ||
		jget(data[0], "b64_json") != "QUJD" || jget(data[0], "mime_type") != "image/png" || jget(data[1], "b64_json") != "REVG" {
		t.Fatalf("answer: %v", body)
	}
	if len(f.bodies) != 2 {
		t.Fatalf("upstream calls: %d", len(f.bodies))
	}
	up := f.bodies[1]
	req, _ := up["request"].(map[string]any)
	if up["model"] != flashImage || up["requestType"] != "agent" || up["userAgent"] != "antigravity" ||
		up["project"] != "p-"+a.email || !strings.HasPrefix(up["requestId"].(string), "agent-") {
		t.Errorf("envelope: %v", up)
	}
	for _, k := range []string{"tools", "labels", "sessionId"} {
		if _, has := req[k]; has {
			t.Errorf("request has %s", k)
		}
	}
	gc, _ := req["generationConfig"].(map[string]any)
	if mods, _ := gc["responseModalities"].([]any); len(mods) != 1 || mods[0] != "IMAGE" ||
		gc["candidateCount"] != float64(1) || jget(gc, "imageConfig", "aspectRatio") != "9:16" {
		t.Errorf("generationConfig: %v", gc)
	}
	ss, _ := req["safetySettings"].([]any)
	if len(ss) != 5 || jget(ss[0], "threshold") != "BLOCK_ONLY_HIGH" {
		t.Errorf("safetySettings: %v", ss)
	}
	if jget(req, "systemInstruction", "parts") == nil || jget(req["contents"].([]any)[0], "role") != "user" {
		t.Errorf("contents/systemInstruction: %v", req)
	}
}

func TestImagesExplicitModelAndRatio(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(imageFrame("QUJD")), sse(imageFrame("QUJD")))
	if w := postImages(br, `{"prompt":"cat","model":"`+flashImage+`","aspect_ratio":"4:5","n":3}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	up := f.bodies[0]
	gc := jget(up, "request", "generationConfig").(map[string]any)
	if up["model"] != flashImage || jget(gc, "imageConfig", "aspectRatio") != "4:5" || gc["candidateCount"] != float64(3) {
		t.Errorf("body: %v", up)
	}
	if w := postImages(br, `{"prompt":"cat","model":"`+flashImage+`"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	gc = jget(f.bodies[1], "request", "generationConfig").(map[string]any)
	if _, has := gc["imageConfig"]; has {
		t.Errorf("imageConfig sent without size or ratio: %v", gc)
	}
}

func TestImagesNoImage502(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(planFrame("PLANNED")), sse(finishFrame(`{"text":"I cannot"}`, "STOP")), sse(finishFrame(`{"text":"I cannot"}`, "STOP")))
	w := postImages(br, `{"prompt":"cat"}`)
	e := errorBody(t, w)
	if w.Code != 502 || e["code"] != "no_image" || e["message"] != "gemini-4-neon returned no image. Try again or change the prompt." ||
		strings.Contains(w.Body.String(), "PLANNED") || strings.Contains(w.Body.String(), "I cannot") {
		t.Fatalf("%d %v", w.Code, e)
	}
	w = postImages(br, `{"prompt":"cat","model":"`+flashImage+`"}`)
	e = errorBody(t, w)
	if w.Code != 502 || e["message"] != flashImage+" returned no image. Try again or change the prompt." {
		t.Fatalf("%d %v", w.Code, e)
	}
}

func TestImagesMissingPrompt400(t *testing.T) {
	_, br, _ := oneAccount(t)
	for _, body := range []string{`{"prompt":"  "}`, `{}`, `{"prompt":"x","n":9}`, `nope`} {
		w := postImages(br, body)
		if w.Code != 400 || errorBody(t, w)["type"] != "invalid_request_error" {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if e := errorBody(t, postImages(br, `{}`)); e["message"] != "prompt is required" {
		t.Errorf("message %v", e["message"])
	}
}

func TestImagesRotates(t *testing.T) {
	f, br, a, b := twoImageAccounts(t, func(*Options) {})
	f.script(a, sse(planFrame("PLANNED")), httpErr(429, quota429Body))
	f.script(b, sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 || f.callsOf(a) != 2 || f.callsOf(b) != 1 {
		t.Fatalf("%d a=%d b=%d %s", w.Code, f.callsOf(a), f.callsOf(b), w.Body.String())
	}
	// The cooldown is the image one: text on neon still uses a.
	if l := mustPick(t, br, neon, nil); l.id != accountID(a.email) {
		t.Errorf("text cooldown changed: picked %s", l.id)
	}
	if l := mustPick(t, br, imageKey(flashImage), nil); l.id != accountID(b.email) {
		t.Errorf("image cooldown missing: picked %s", l.id)
	}
}

func TestImagesAllOut429(t *testing.T) {
	f, br, a, _ := twoImageAccounts(t, func(*Options) {})
	f.script(a, sse(planFrame("PLANNED")))
	k := imageKey(flashImage)
	br.report(mustPick(t, br, k, nil), k, quotaErr(40*time.Minute))
	br.report(mustPick(t, br, k, nil), k, quotaErr(2*time.Hour))
	w := postImages(br, `{"prompt":"cat"}`)
	e := errorBody(t, w)
	if w.Code != 429 || w.Header().Get("Retry-After") != "" || e["code"] != "usage_limit_reached" || e["resets_at"] == nil {
		t.Fatalf("%d %v", w.Code, e)
	}
}

func TestImagesTransientThenOut502(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(planFrame("PLANNED")), httpErr(500, `{"error":{"code":500,"message":"x","status":"INTERNAL"}}`))
	w := postImages(br, `{"prompt":"cat"}`)
	e := errorBody(t, w)
	if w.Code != 502 || e["code"] != "server_error" || e["message"] != "Google did not answer. Try again." {
		t.Fatalf("%d %v", w.Code, e)
	}
}

func TestImagesUnknownModel400(t *testing.T) {
	_, br, _ := oneAccount(t)
	w := postImages(br, `{"prompt":"cat","model":"gemini-9-nope"}`)
	e := errorBody(t, w)
	if w.Code != 400 || e["code"] != "model_not_found" || e["message"] != "No Google account can use gemini-9-nope." {
		t.Fatalf("%d %v", w.Code, e)
	}
}

// With a refreshed pool (model list known) the image models are pickable
// under their image keys although Models() hides them.
func TestImagesKnownListPicksImageKeys(t *testing.T) {
	_, br, a := oneAccount(t)
	for _, m := range br.Models() {
		if imageOnly(m.ID) {
			t.Fatalf("Models() lists %s", m.ID)
		}
	}
	for _, model := range []string{neon, flashImage} {
		if l := mustPick(t, br, imageKey(model), nil); l.id != accountID(a.email) {
			t.Errorf("%s: picked %s", model, l.id)
		}
	}
}

func TestImagesAllCandidates(t *testing.T) {
	f, br, a := oneAccount(t)
	two := `{"response":{"candidates":[` +
		`{"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"QUJD"}}]}},` +
		`{"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/jpeg","data":"REVG"}}]}}]}}`
	f.script(a, sse(planFrame("PLANNED")), sse(two))
	w := postImages(br, `{"prompt":"cat","n":2}`)
	data, _ := decodeBody(t, w)["data"].([]any)
	if w.Code != 200 || len(data) != 2 || jget(data[1], "b64_json") != "REVG" || jget(data[1], "mime_type") != "image/jpeg" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestImagesUnknownModelListStillServes(t *testing.T) {
	f, br, a := unknownList(t)
	f.script(a, sse(planFrame("PLANNED")), sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat","model":"gemini-3-pro"}`)
	if w.Code != 200 || decodeBody(t, w)["model"] != "gemini-3-pro" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 2 || f.bodies[0]["model"] != "gemini-3-pro" || f.bodies[1]["model"] != flashImage || userText(f.bodies[1]) != "PLANNED" {
		t.Errorf("upstream: %v", f.bodies)
	}
}

func TestImagesStallRotates(t *testing.T) {
	f, br, a, b := twoImageAccounts(t, shortLimits)
	f.script(a, sse(planFrame("PLANNED")), stalled())
	f.script(b, sse(imageFrame("QUJD")))
	start := time.Now()
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 || f.callsOf(a) != 2 || f.callsOf(b) != 1 {
		t.Fatalf("%d a=%d b=%d %s", w.Code, f.callsOf(a), f.callsOf(b), w.Body.String())
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestImagesNeonPlansThenRenders(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(planFrame("PLANNED")), sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat","size":"1080x1920"}`)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	body := decodeBody(t, w)
	data, _ := body["data"].([]any)
	if body["model"] != neon || len(data) != 1 || jget(data[0], "b64_json") != "QUJD" {
		t.Fatalf("answer: %v", body)
	}
	if len(f.bodies) != 2 {
		t.Fatalf("upstream calls: %d", len(f.bodies))
	}
	plan := f.bodies[0]
	preq, _ := plan["request"].(map[string]any)
	if plan["model"] != "gemini-4-neon-high" || plan["requestType"] != "agent" || plan["userAgent"] != "antigravity" ||
		plan["project"] != "p-"+a.email || !strings.HasPrefix(fmt.Sprint(plan["requestId"]), "agent-") || userText(plan) != "cat" {
		t.Errorf("plan envelope: %v", plan)
	}
	tools, _ := preq["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("plan tools: %v", preq["tools"])
	}
	decls, _ := jget(tools[0], "functionDeclarations").([]any)
	if len(decls) != 1 || jget(decls[0], "name") != "image_gen" ||
		jget(decls[0], "parameters", "properties", "prompt", "type") != "STRING" {
		t.Fatalf("plan tool: %v", tools[0])
	}
	if req, _ := jget(decls[0], "parameters", "required").([]any); len(req) != 1 || req[0] != "prompt" {
		t.Errorf("plan tool required: %v", decls[0])
	}
	if _, has := preq["toolConfig"]; has {
		t.Errorf("plan has toolConfig: %v", preq)
	}
	if gc, _ := preq["generationConfig"].(map[string]any); gc["responseModalities"] != nil || gc["imageConfig"] != nil {
		t.Errorf("plan generationConfig: %v", gc)
	}
	if !strings.Contains(fmt.Sprint(jget(preq, "systemInstruction")), "call image_gen exactly once") {
		t.Errorf("plan systemInstruction: %v", preq["systemInstruction"])
	}
	render := f.bodies[1]
	if render["model"] != flashImage || userText(render) != "PLANNED" ||
		jget(render, "request", "generationConfig", "imageConfig", "aspectRatio") != "9:16" {
		t.Errorf("render: %v", render)
	}
	if rreq, _ := render["request"].(map[string]any); rreq["tools"] != nil {
		t.Errorf("render has tools")
	}
}

func TestImagesNeonNoCallUsesUserPrompt(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(finishFrame(`{"text":"Here is a lovely cat prompt"}`, "STOP")), sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 || decodeBody(t, w)["model"] != neon {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 2 || f.bodies[1]["model"] != flashImage || userText(f.bodies[1]) != "cat" {
		t.Fatalf("upstream: %v", f.bodies)
	}
}

func TestImagesNeonEmptyPlannedPromptUsesUserPrompt(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(planFrame("  ")), sse(imageFrame("QUJD")))
	if w := postImages(br, `{"prompt":"cat"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 2 || userText(f.bodies[1]) != "cat" {
		t.Fatalf("upstream: %v", f.bodies)
	}
}

func TestImagesNeonPlanFailureStillRenders(t *testing.T) {
	f, br, a, b := twoAccounts(t)
	f.script(a, httpErr(429, quota429Body), sse(imageFrame("QUJD")))
	f.script(b, httpErr(429, quota429Body))
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 || decodeBody(t, w)["model"] != neon {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 3 || f.bodies[0]["model"] != "gemini-4-neon-high" || f.bodies[1]["model"] != "gemini-4-neon-high" ||
		f.bodies[2]["model"] != flashImage || userText(f.bodies[2]) != "cat" {
		t.Fatalf("upstream: %v", f.bodies)
	}
	// The text quota is spent on both accounts; images still pick a.
	if _, err := br.pick(t.Context(), neon, nil); err == nil {
		t.Errorf("text key still pickable")
	}
	if l := mustPick(t, br, imageKey(flashImage), nil); l.id != accountID(a.email) {
		t.Errorf("image key: picked %s", l.id)
	}
}

func TestImagesFlashImageDirect(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat","model":"`+flashImage+`","size":"1080x1920"}`)
	if w.Code != 200 || decodeBody(t, w)["model"] != flashImage {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 1 || f.bodies[0]["model"] != flashImage || userText(f.bodies[0]) != "cat" ||
		jget(f.bodies[0], "request", "generationConfig", "imageConfig", "aspectRatio") != "9:16" {
		t.Fatalf("upstream: %v", f.bodies)
	}
}

// oneImageAccount is oneAccount with test hooks set before Start.
func oneImageAccount(t *testing.T, set func(*Options)) (*agFixture, *Bridge, *fakeAccount) {
	f := newAgFixture(t, acctA())
	set(&f.opts)
	a := f.accts["rt-a"]
	return f, f.start(f.seed(a, "free-tier")), a
}

// A transient plan failure does not set the account aside: the render still
// runs on it with the user's prompt.
func TestImagesNeonPlanTransientFailureStillRenders(t *testing.T) {
	f, br, a := oneAccount(t)
	f.script(a, httpErr(500, `{"error":{"code":500,"message":"x","status":"INTERNAL"}}`), sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 || decodeBody(t, w)["model"] != neon {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 2 || f.bodies[1]["model"] != flashImage || userText(f.bodies[1]) != "cat" {
		t.Fatalf("upstream: %v", f.bodies)
	}
	if l := mustPick(t, br, neon, nil); l.id != accountID(a.email) {
		t.Errorf("text key: picked %s", l.id)
	}
}

func TestImagesNeonPlanStallStillRenders(t *testing.T) {
	f, br, a := oneImageAccount(t, shortLimits)
	f.script(a, stalled(), sse(imageFrame("QUJD")))
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 2 || f.bodies[1]["model"] != flashImage || userText(f.bodies[1]) != "cat" {
		t.Fatalf("upstream: %v", f.bodies)
	}
}

// A plan that keeps streaming text without a call is cut at the plan limit.
func TestImagesNeonPlanTimeoutStillRenders(t *testing.T) {
	f, br, a := oneImageAccount(t, func(o *Options) { o.planLimit = 300 * time.Millisecond })
	chatter := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			fmt.Fprintf(w, "data: %s\n\n", frame(`{"text":"thinking "}`, ""))
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(30 * time.Millisecond):
			}
		}
	}
	f.script(a, chatter, sse(imageFrame("QUJD")))
	start := time.Now()
	w := postImages(br, `{"prompt":"cat"}`)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(f.bodies) != 2 || f.bodies[1]["model"] != flashImage || userText(f.bodies[1]) != "cat" {
		t.Fatalf("upstream: %v", f.bodies)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

// A client that leaves during the plan gets no render call and no answer.
func TestImagesNeonClientGoneDuringPlan(t *testing.T) {
	f, br, a := oneAccount(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.script(a, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}, sse(imageFrame("QUJD")))
	r := httptest.NewRequest(http.MethodPost, "/bridge/v1/images/generations", strings.NewReader(`{"prompt":"cat"}`)).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+br.Key())
	w := httptest.NewRecorder()
	br.Handler().ServeHTTP(w, r)
	if f.callsOf(a) != 1 || w.Body.Len() != 0 {
		t.Fatalf("calls=%d body=%q", f.callsOf(a), w.Body.String())
	}
}
