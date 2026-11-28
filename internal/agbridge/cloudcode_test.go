package agbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testCloud(base, sandbox, manifest string) *cloudClient {
	return newCloudClient(Options{
		cloudBase: base, cloudSandbox: sandbox, manifestURL: manifest,
		pollEvery: time.Millisecond,
	})
}

func readJSON(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	if len(b) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			t.Errorf("bad request body %q: %v", b, err)
			return nil
		}
	}
	return m
}

func TestUserAgentFormat(t *testing.T) {
	c := testCloud("http://x", "", "")
	re := regexp.MustCompile(`^antigravity/hub/2\.32\.1 \(aidev_client; os_type=(darwin|linux|windows); arch=(arm64|amd64); cl=963137146\)$`)
	if !re.MatchString(c.userAgent()) {
		t.Errorf("user agent = %q", c.userAgent())
	}
}

func TestRefreshVersionNewerOnly(t *testing.T) {
	var body atomic.Value
	var status atomic.Int32
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s := int(status.Load()); s != 200 {
			w.WriteHeader(s)
			return
		}
		fmt.Fprint(w, body.Load().(string))
	}))
	defer srv.Close()
	c := testCloud("http://x", "", srv.URL)

	body.Store("version: 2.40.0\npath: x.zip\n")
	c.refreshVersion(context.Background())
	if c.version() != "2.40.0" {
		t.Fatalf("version = %q, want 2.40.0", c.version())
	}
	body.Store("version: 2.10.0\n")
	c.refreshVersion(context.Background())
	if c.version() != "2.40.0" {
		t.Errorf("older manifest changed version to %q", c.version())
	}
	body.Store("version: not-a-version\n")
	c.refreshVersion(context.Background())
	if c.version() != "2.40.0" {
		t.Errorf("junk manifest changed version to %q", c.version())
	}
	status.Store(500)
	c.refreshVersion(context.Background())
	if c.version() != "2.40.0" {
		t.Errorf("500 changed version to %q", c.version())
	}
	if !strings.Contains(c.userAgent(), "hub/2.40.0 ") {
		t.Errorf("user agent = %q", c.userAgent())
	}
}

func TestDiscoverProjectExisting(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1internal:loadCodeAssist" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "antigravity/hub/") {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		m := readJSON(t, r)
		md, _ := m["metadata"].(map[string]any)
		if md["ideType"] != "ANTIGRAVITY" || md["ideName"] != "antigravity" || md["ideVersion"] != "2.32.1" {
			t.Errorf("metadata = %v", md)
		}
		fmt.Fprint(w, `{"cloudaicompanionProject":{"id":"p-1"},"currentTier":{"id":"free-tier"},"allowedTiers":[{"id":"free-tier"}]}`)
	}))
	defer srv.Close()
	c := testCloud(srv.URL, "", "")
	project, tier, err := c.discoverProject(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if project != "p-1" || tier != "free-tier" {
		t.Errorf("project, tier = %q, %q", project, tier)
	}
	if calls != 2 { // loadCodeAssist, then the re-call that carries the project id
		t.Errorf("calls = %d, want 2", calls)
	}
}

func TestDiscoverProjectOnboards(t *testing.T) {
	var loads, onboards, polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1internal:loadCodeAssist":
			loads++
			if onboards == 0 {
				fmt.Fprint(w, `{"allowedTiers":[{"id":"free-tier"}]}`)
				return
			}
			fmt.Fprint(w, `{"cloudaicompanionProject":"p-2","currentTier":{"id":"free-tier"},"paidTier":{"id":"free-tier"}}`)
		case r.URL.Path == "/v1internal:onboardUser":
			onboards++
			m := readJSON(t, r)
			if m["tierId"] != "free-tier" {
				t.Errorf("onboard body = %v", m)
			}
			fmt.Fprint(w, `{"done":false,"name":"operations/x"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1internal/operations/x":
			polls++
			if polls < 2 {
				fmt.Fprint(w, `{"done":false,"name":"operations/x"}`)
				return
			}
			fmt.Fprint(w, `{"done":true}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	c := testCloud(srv.URL, "", "")
	project, _, err := c.discoverProject(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if project != "p-2" || onboards != 1 || polls != 2 || loads < 2 {
		t.Errorf("project=%q onboards=%d polls=%d loads=%d", project, onboards, polls, loads)
	}
}

func TestDiscoverProjectIneligible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ineligibleTiers":[{"tierId":"free-tier","reasonMessage":"Not available in your country"}]}`)
	}))
	defer srv.Close()
	c := testCloud(srv.URL, "", "")
	_, _, err := c.discoverProject(context.Background(), "tok")
	if err == nil || !strings.Contains(err.Error(), "Not available in your country") {
		t.Errorf("err = %v", err)
	}
}

func TestDiscoverProjectNoProject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"currentTier":{"id":"free-tier"},"allowedTiers":[{"id":"free-tier"}]}`)
	}))
	defer srv.Close()
	c := testCloud(srv.URL, "", "")
	if _, _, err := c.discoverProject(context.Background(), "tok"); err == nil {
		t.Error("missing project should fail")
	}
}

func TestFetchModelsParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1internal:fetchAvailableModels" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if m := readJSON(t, r); m["project"] != "p-1" {
			t.Errorf("body = %v", m)
		}
		fmt.Fprint(w, `{"models":{
"claude-sonnet-5-5-high":{"displayName":"Claude Sonnet 5.5","maxTokens":1000000,"maxOutputTokens":128000,"quotaInfo":{"remainingFraction":0.4,"resetTime":"2026-11-30T10:00:00Z"}},
"gemini-4-neon-high":{"displayName":"Gemini 4 Neon","maxTokens":1048576,"maxOutputTokens":262144,"quotaInfo":{"resetTime":"2026-11-30T11:00:00Z"}},
"gemini-2.5-pro":{"displayName":"old pro"},
"chat_20706":{"displayName":"chat"},
"chat_23310":{"displayName":"chat2"},
"hidden-model":{"displayName":"Hidden","isInternal":true},
"gemini-4-neon-disabled":{"displayName":"Gemini 4 Neon"},
"plain":{}
}}`)
	}))
	defer srv.Close()
	c := testCloud(srv.URL, "", "")
	ms, err := c.fetchModels(context.Background(), "tok", "p-1")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]remoteModel{}
	for _, m := range ms {
		by[m.ID] = m
	}
	if len(by) != 3 {
		t.Fatalf("models = %v", ms)
	}
	s := by["claude-sonnet-5-5-high"]
	if s.Label != "Claude Sonnet 5.5" || s.ContextWindow != 1000000 || s.MaxOutput != 128000 {
		t.Errorf("sonnet = %+v", s)
	}
	if len(s.Quota) != 1 || s.Quota[0].Remaining != 0.4 || s.Quota[0].ResetAt.IsZero() {
		t.Errorf("sonnet quota = %+v", s.Quota)
	}
	n := by["gemini-4-neon-high"]
	if len(n.Quota) != 1 || n.Quota[0].Remaining != 0 || n.Quota[0].ResetAt.IsZero() {
		t.Errorf("reset without fraction should read exhausted: %+v", n.Quota)
	}
	p := by["plain"]
	if p.Label != "plain" || p.ContextWindow != 200000 || p.MaxOutput != 64000 {
		t.Errorf("defaults = %+v", p)
	}
}

func TestQuotaSummaryParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1internal:retrieveUserQuotaSummary" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-client-name") != "antigravity" || r.Header.Get("x-client-version") != "2.32.1" {
			t.Errorf("client headers = %q %q", r.Header.Get("x-client-name"), r.Header.Get("x-client-version"))
		}
		fmt.Fprint(w, `{"quotaSummary":{"groups":[
{"displayName":"Gemini models","buckets":[{"bucketId":"g-5h","window":"5h","remainingFraction":0.75,"resetTime":"2026-11-29T10:00:00Z"}]},
{"displayName":"Claude and GPT models","buckets":[{"bucketId":"3p-weekly","window":"weekly","remainingFraction":0.2,"resetTime":"2026-12-02T00:00:00Z"},{"bucketId":"3p-5h","window":"5h","disabled":true}]}
]}}`)
	}))
	defer srv.Close()
	c := testCloud(srv.URL, "", "")
	gs, err := c.quotaSummary(context.Background(), "tok", "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].Family != familyGemini || gs[1].Family != familyClaude {
		t.Fatalf("groups = %+v", gs)
	}
	g := gs[0].Windows
	if len(g) != 1 || g[0].Label != "Gemini · 5h" || g[0].Remaining != 0.75 || g[0].ResetAt.IsZero() {
		t.Errorf("gemini = %+v", g)
	}
	cl := gs[1].Windows
	if len(cl) != 2 || cl[0].Label != "Claude & GPT · weekly" || cl[0].Remaining != 0.2 {
		t.Fatalf("claude = %+v", cl)
	}
	if cl[1].Label != "Claude & GPT · 5h" || cl[1].Remaining != 0 {
		t.Errorf("disabled 5h should read 0: %+v", cl[1])
	}
}

func TestQuotaSummaryUnnamedBuckets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"groups":[{"displayName":"Gemini","buckets":[
{"remainingFraction":0.5,"resetTime":"2026-11-29T10:00:00Z"},
{"remainingFraction":0.9,"resetTime":"2026-12-05T10:00:00Z"}]}]}`)
	}))
	defer srv.Close()
	gs, err := testCloud(srv.URL, "", "").quotaSummary(context.Background(), "tok", "")
	if err != nil || len(gs) != 1 || len(gs[0].Windows) != 2 {
		t.Fatalf("gs=%+v err=%v", gs, err)
	}
	if gs[0].Windows[0].Label != "Gemini · daily" || gs[0].Windows[1].Label != "Gemini · weekly" {
		t.Errorf("windows = %+v", gs[0].Windows)
	}
}

func TestStreamFailsOverToSandbox(t *testing.T) {
	var prodCalls, sbCalls int
	var prodStatus atomic.Int32
	prodStatus.Store(429)
	prod := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prodCalls++
		if r.URL.Path != "/v1internal:streamGenerateContent" || r.URL.RawQuery != "alt=sse" {
			t.Errorf("url = %s", r.URL.String())
		}
		if r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("headers = %v", r.Header)
		}
		w.WriteHeader(int(prodStatus.Load()))
		fmt.Fprint(w, `{"error":{"code":429,"message":"secret","status":"RESOURCE_EXHAUSTED"}}`)
	}))
	defer prod.Close()
	sb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sbCalls++
		b, _ := io.ReadAll(r.Body)
		if string(b) != `{"x":1}` {
			t.Errorf("sandbox body = %q", b)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer sb.Close()
	c := testCloud(prod.URL, sb.URL, "")

	resp, err := c.stream(context.Background(), "tok", []byte(`{"x":1}`), "text/event-stream")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if prodCalls != 1 || sbCalls != 1 {
		t.Errorf("prod=%d sandbox=%d", prodCalls, sbCalls)
	}

	prodStatus.Store(400)
	_, err = c.stream(context.Background(), "tok", []byte(`{"x":1}`), "text/event-stream")
	var ue *upstreamError
	if !errors.As(err, &ue) || ue.Status != 400 {
		t.Fatalf("err = %v", err)
	}
	if sbCalls != 1 {
		t.Errorf("a 400 must not reach the sandbox (calls=%d)", sbCalls)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("error leaks body: %v", err)
	}
}

func TestModelsFailOverWhenProductionHangs(t *testing.T) {
	release := make(chan struct{})
	prod := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer prod.Close()
	defer close(release)
	sb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"models":{"m":{"displayName":"M"}}}`)
	}))
	defer sb.Close()
	c := testCloud(prod.URL, sb.URL, "")
	c.modelTimeout = 50 * time.Millisecond
	ms, err := c.fetchModels(context.Background(), "tok", "p")
	if err != nil || len(ms) != 1 {
		t.Fatalf("ms=%v err=%v", ms, err)
	}
}

func TestDroppedConnectionIsTransient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()
	_, err := testCloud(srv.URL, "", "").stream(context.Background(), "tok", []byte(`{}`), "text/event-stream")
	if err == nil {
		t.Fatal("want an error")
	}
	if c, _ := classify(err); c != classTransient {
		t.Errorf("class = %d, want transient (err %v)", c, err)
	}
}
