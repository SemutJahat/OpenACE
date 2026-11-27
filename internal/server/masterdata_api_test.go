package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"openace/internal/store"
)

func seedCopywriting(t *testing.T, e *testEnv, name, sigKey, prodID string) store.Copywriting {
	t.Helper()
	c, err := e.st.CreateCopywriting(context.Background(), store.Copywriting{
		Name: name, Language: "id", SigKey: sigKey, Format: "# Format", Transcript: "rahasia transkrip",
		Source:    store.SourceInfo{Key: "youtube:" + sigKey, URL: "https://y/" + sigKey, Platform: "youtube", Creator: "Budi", Title: "T"},
		Signature: json.RawMessage(`{"hookType":"Tanya"}`), ProductionID: prodID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCopywritingRoutes(t *testing.T) {
	e, _ := masterEnv(t)
	a := seedCopywriting(t, e.testEnv, "Hook tanya", "aaaaaaaaaaa", "gone")
	seedCopywriting(t, e.testEnv, "Cerita", "bbbbbbbbbbb", "")

	type cw struct {
		ID, Name, Format, Transcript, ProductionID string
		ProductionExists                           bool
		Signature                                  map[string]any
		Source                                     struct{ Key, Creator string }
	}
	code, body := e.do(t, "GET", "/api/copywritings", nil)
	var list []cw
	if code != 200 || json.Unmarshal(body, &list) != nil || len(list) != 2 {
		t.Fatalf("list: %d %s", code, body)
	}
	for _, c := range list {
		if c.Transcript != "" || c.Format != "" || c.Signature["hookType"] == nil {
			t.Fatalf("list item: %+v", c)
		}
	}
	code, body = e.do(t, "GET", "/api/copywritings?q=cerita", nil)
	if json.Unmarshal(body, &list); code != 200 || len(list) != 1 || list[0].Name != "Cerita" {
		t.Fatalf("q: %d %s", code, body)
	}
	code, body = e.do(t, "GET", "/api/copywritings/"+a.ID, nil)
	var one cw
	if code != 200 || json.Unmarshal(body, &one) != nil || one.Transcript != "rahasia transkrip" || one.ProductionExists || one.Source.Creator != "Budi" {
		t.Fatalf("get: %d %s", code, body)
	}
	if code, _ = e.do(t, "GET", "/api/copywritings/nope", nil); code != 404 {
		t.Fatalf("get missing: %d", code)
	}

	code, body = e.do(t, "PUT", "/api/copywritings/"+a.ID, map[string]any{"name": "Baru", "format": "# Baru", "transcript": "ubah"})
	one = cw{}
	if code != 200 || json.Unmarshal(body, &one) != nil || one.Name != "Baru" || one.Format != "# Baru" || one.Transcript != "rahasia transkrip" {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, _ = e.do(t, "PUT", "/api/copywritings/"+a.ID, map[string]any{"name": " ", "format": "x"}); code != 400 {
		t.Fatalf("empty name: %d", code)
	}
	if code, _ = e.do(t, "PUT", "/api/copywritings/"+a.ID, map[string]any{"name": strings.Repeat("a", 121)}); code != 400 {
		t.Fatalf("long name: %d", code)
	}
	if code, _ = e.do(t, "PUT", "/api/copywritings/nope", map[string]any{"name": "x"}); code != 404 {
		t.Fatalf("put missing: %d", code)
	}
	if code, _ = e.do(t, "DELETE", "/api/copywritings/"+a.ID, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ = e.do(t, "GET", "/api/copywritings/"+a.ID, nil); code != 404 {
		t.Fatalf("get after delete: %d", code)
	}
	if code, _ = e.do(t, "DELETE", "/api/copywritings/"+a.ID, nil); code != 404 {
		t.Fatalf("delete twice: %d", code)
	}
}

func TestVisualStyleRoutes(t *testing.T) {
	e, root := masterEnv(t)
	v, err := e.st.CreateVisualStyle(context.Background(), store.VisualStyle{
		Name: "Clay", Summary: "ringkas", Family: "Tactile & Stop-Motion", ArtStyle: "Claymation", SigKey: "k1", Style: "# Gaya",
		Frames: []string{"01.jpg"}, Signature: json.RawMessage(`{"a":1}`),
		Sources: []store.SourceInfo{{Key: "youtube:aaaaaaaaaaa", Platform: "youtube"}, {Key: "youtube:bbbbbbbbbbb"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.CreateVisualStyle(context.Background(), store.VisualStyle{Name: "Anime", Family: "2D & Anime", ArtStyle: "Anime", SigKey: "k2",
		Sources: []store.SourceInfo{{Key: "youtube:ccccccccccc"}, {Key: "youtube:ddddddddddd"}}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "visual", v.ID)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "01.jpg"), []byte("JPEGDATA"), 0o644)
	os.WriteFile(filepath.Join(dir, "02.jpg"), []byte("other"), 0o644)

	type vs struct {
		ID, Name, Style, Family string
		Frames                  []string
		Sources                 []map[string]any
	}
	code, body := e.do(t, "GET", "/api/visual-styles", nil)
	var list []vs
	if code != 200 || json.Unmarshal(body, &list) != nil || len(list) != 2 {
		t.Fatalf("list: %d %s", code, body)
	}
	for _, x := range list {
		if x.Style != "" {
			t.Fatalf("list leaks style: %+v", x)
		}
	}
	code, body = e.do(t, "GET", "/api/visual-styles?family="+"2D%20%26%20Anime", nil)
	if json.Unmarshal(body, &list); code != 200 || len(list) != 1 || list[0].Name != "Anime" {
		t.Fatalf("family: %d %s", code, body)
	}
	code, body = e.do(t, "GET", "/api/visual-styles/"+v.ID, nil)
	var one vs
	if code != 200 || json.Unmarshal(body, &one) != nil || one.Style != "# Gaya" || len(one.Frames) != 1 || len(one.Sources) != 2 {
		t.Fatalf("get: %d %s", code, body)
	}
	code, body = e.do(t, "PUT", "/api/visual-styles/"+v.ID, map[string]any{"name": "Clay2", "summary": "s2", "style": "# Baru"})
	one = vs{}
	if code != 200 || json.Unmarshal(body, &one) != nil || one.Name != "Clay2" || one.Style != "# Baru" {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, _ = e.do(t, "PUT", "/api/visual-styles/"+v.ID, map[string]any{"name": ""}); code != 400 {
		t.Fatalf("put empty: %d", code)
	}
	long := strings.Repeat("é", mdMaxSummary+1)
	if code, body = e.do(t, "PUT", "/api/visual-styles/"+v.ID, map[string]any{"name": "Clay2", "summary": long}); code != 400 ||
		!strings.Contains(string(body), "summary must be at most 1000 characters") {
		t.Fatalf("put long summary: %d %s", code, body)
	}
	if code, _ = e.do(t, "PUT", "/api/visual-styles/"+v.ID, map[string]any{"name": "Clay2", "summary": long[:2*mdMaxSummary], "style": "# Baru"}); code != 200 {
		t.Fatalf("put max summary: %d", code)
	}

	code, body = e.do(t, "GET", "/api/visual-styles/"+v.ID+"/frames/01.jpg", nil)
	if code != 200 || string(body) != "JPEGDATA" {
		t.Fatalf("frame: %d %s", code, body)
	}
	res, err := http.Get(e.ts.URL + "/api/visual-styles/" + v.ID + "/frames/01.jpg")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("X-Content-Type-Options") != "nosniff" ||
		res.Header.Get("Content-Security-Policy") != "sandbox; default-src 'none'" {
		t.Fatalf("frame headers: %v", res.Header)
	}
	for _, name := range []string{"02.jpg", "..%2Fx", "x.jpg", "01.png"} {
		if code, _ = e.do(t, "GET", "/api/visual-styles/"+v.ID+"/frames/"+name, nil); code != 404 {
			t.Fatalf("frame %s: %d", name, code)
		}
	}
	if code, _ = e.do(t, "DELETE", "/api/visual-styles/"+v.ID, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder remains: %v", err)
	}
	if code, _ = e.do(t, "GET", "/api/visual-styles/"+v.ID, nil); code != 404 {
		t.Fatalf("get after delete: %d", code)
	}
}

func TestVisualTaxonomy(t *testing.T) {
	e := newEnv(t)
	code, body := e.do(t, "GET", "/api/visual-taxonomy", nil)
	var tx struct {
		Families []struct {
			Name      string
			ArtStyles []string
		}
	}
	if code != 200 || json.Unmarshal(body, &tx) != nil || len(tx.Families) != 6 {
		t.Fatalf("taxonomy: %d %s", code, body)
	}
	if tx.Families[0].Name != "2D & Anime" || tx.Families[4].Name != "Motion Graphics" || tx.Families[5].Name != "Live Action & Lainnya" {
		t.Fatalf("order: %+v", tx.Families)
	}
	wantMG := []string{"Frame-by-Frame", "Isometric 2.5D", "Flat Vector", "Line Art", "3D Render", "Shape Morph", "Sticker Explainer", "Cyberpunk HUD", "Collage", "Aurora & Glassmorphism", "Geometric Bauhaus", "80s Synthwave", "Pixel Art", "Liquid Motion", "Variety Captions"}
	if got := tx.Families[4].ArtStyles; !reflect.DeepEqual(got, wantMG) {
		t.Fatalf("motion graphics styles: %v", got)
	}
	found := false
	for _, f := range tx.Families {
		if f.Name == "Tactile & Stop-Motion" {
			for _, a := range f.ArtStyles {
				found = found || a == "Claymation"
			}
		}
	}
	if !found {
		t.Fatalf("no Claymation: %s", body)
	}
}

func TestMasterdataEvents(t *testing.T) {
	e, _ := masterEnv(t)
	c := seedCopywriting(t, e.testEnv, "Hook", "aaaaaaaaaaa", "")
	events, stop := e.srv.events.subscribe()
	defer stop()
	if code, _ := e.do(t, "PUT", "/api/copywritings/"+c.ID, map[string]any{"name": "Baru"}); code != 200 {
		t.Fatalf("put: %d", code)
	}
	select {
	case b := <-events:
		var ev struct {
			Type string
			Data struct {
				ID      string
				Deleted bool
			}
		}
		if json.Unmarshal(b, &ev) != nil || ev.Type != "copywriting" || ev.Data.ID != c.ID || ev.Data.Deleted {
			t.Fatalf("event %s", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	e.do(t, "DELETE", "/api/copywritings/"+c.ID, nil)
	select {
	case b := <-events:
		if !strings.Contains(string(b), `"deleted":true`) {
			t.Fatalf("event %s", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no delete event")
	}
	_ = http.StatusOK
}
