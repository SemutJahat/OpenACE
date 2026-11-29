package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"openace/internal/secrets"
	"openace/internal/store"
)

func TestMigrateLegacyYouTube(t *testing.T) {
	g := newFakeGoogle(t)
	e := ytEnv(t, g)
	e.setYTClient(t)
	ctx := context.Background()
	e.seedTokenAt(t, "youtube-token")
	_ = e.st.PutSetting(ctx, "youtube.channel", testChannelTitle)
	_ = e.st.PutSetting(ctx, "youtube.channelId", "UC123")

	if err := e.srv.migrateLegacyYouTube(ctx); err != nil {
		t.Fatal(err)
	}
	check := func() string {
		t.Helper()
		accts := e.ytAccounts(t)
		if len(accts) != 1 || accts[0].Name != testChannelTitle || accts[0].ExternalID != "UC123" || accts[0].PersonaID != "" || !accts[0].Connected {
			t.Fatalf("accounts %+v", accts)
		}
		if tok, ok := e.readToken(t, "youtube-token:"+accts[0].ID); !ok || tok.RefreshToken != testRefresh {
			t.Fatalf("token %+v %v", tok, ok)
		}
		if _, _, err := e.st.GetCredential(ctx, "youtube-token"); err != store.ErrNotFound {
			t.Fatalf("legacy token kept: %v", err)
		}
		for _, k := range []string{"youtube.channel", "youtube.channelId"} {
			if v, _ := e.st.GetSetting(ctx, k); v != "" {
				t.Fatalf("%s kept: %q", k, v)
			}
		}
		return accts[0].ID
	}
	id := check()
	// A second run changes nothing.
	if err := e.srv.migrateLegacyYouTube(ctx); err != nil {
		t.Fatal(err)
	}
	if again := check(); again != id {
		t.Fatalf("account replaced: %s, was %s", again, id)
	}
	// A legacy token left beside an account for its channel (a run cut
	// short) is only removed: still one account, its token kept.
	e.seedTokenAt(t, "youtube-token")
	_ = e.st.PutSetting(ctx, "youtube.channelId", "UC123")
	if err := e.srv.migrateLegacyYouTube(ctx); err != nil {
		t.Fatal(err)
	}
	if again := check(); again != id {
		t.Fatalf("account replaced: %s, was %s", again, id)
	}
}

// New itself moves the legacy YouTube connection: the data is seeded before
// the server is built, and nothing calls migrateLegacyYouTube by hand.
func TestNewMigratesLegacyYouTube(t *testing.T) {
	e := newEnvWith(t, func(c *Config) {
		b, err := secrets.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c.Secrets = b
		sealed, err := b.Seal([]byte(`{"refreshToken":"` + testRefresh + `","scope":"s"}`))
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if err := c.Store.PutCredential(ctx, "youtube-token", sealed); err != nil {
			t.Fatal(err)
		}
		_ = c.Store.PutSetting(ctx, "youtube.channel", testChannelTitle)
		_ = c.Store.PutSetting(ctx, "youtube.channelId", "UC123")
	})
	accts := e.ytAccounts(t)
	if len(accts) != 1 || accts[0].Name != testChannelTitle || accts[0].ExternalID != "UC123" {
		t.Fatalf("accounts %+v", accts)
	}
	if _, ok := e.readToken(t, "youtube-token:"+accts[0].ID); !ok {
		t.Fatal("token not moved to the per-account key")
	}
}

func TestMigrateLegacyYouTubeEmptySettings(t *testing.T) {
	e := ytEnv(t, newFakeGoogle(t))
	ctx := context.Background()
	e.seedTokenAt(t, "youtube-token")
	for range 2 {
		if err := e.srv.migrateLegacyYouTube(ctx); err != nil {
			t.Fatal(err)
		}
	}
	accts, err := e.st.ListSocialAccounts(ctx)
	if err != nil || len(accts) != 1 || accts[0].Name != "YouTube channel" || accts[0].Platform != "youtube" || accts[0].ExternalID != "" {
		t.Fatalf("accounts %+v %v", accts, err)
	}
	if _, ok := e.readToken(t, "youtube-token:"+accts[0].ID); !ok {
		t.Fatal("token not moved")
	}
	if _, _, err := e.st.GetCredential(ctx, "youtube-token"); err != store.ErrNotFound {
		t.Fatalf("legacy token kept: %v", err)
	}
}

// Without a legacy token the migration does nothing, settings or not.
func TestMigrateLegacyYouTubeNothing(t *testing.T) {
	e := ytEnv(t, nil)
	ctx := context.Background()
	_ = e.st.PutSetting(ctx, "youtube.channel", "Sisa")
	if err := e.srv.migrateLegacyYouTube(ctx); err != nil {
		t.Fatal(err)
	}
	if accts, _ := e.st.ListSocialAccounts(ctx); len(accts) != 0 {
		t.Fatalf("accounts %+v", accts)
	}
}

func TestSocialAccountsCRUD(t *testing.T) {
	e := ytEnv(t, newFakeGoogle(t))
	logs := captureLog(t)
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	brand := e.persona(t, "Merek")

	for _, c := range []struct {
		body map[string]any
		msg  string
	}{
		{map[string]any{"platform": "youtube", "name": "Kanal"}, "Connect YouTube channels with Connect channel"},
		{map[string]any{"platform": "myspace", "name": "X"}, "platform must be instagram, facebook or tiktok"},
		{map[string]any{"platform": "instagram", "name": "  "}, "name is required"},
		{map[string]any{"platform": "instagram", "name": "IG", "personaId": "nope"}, "brand not found"},
		{map[string]any{"platform": "instagram", "name": "IG", "url": "javascript:alert(1)"}, "url must start with http:// or https://"},
		{map[string]any{"platform": "instagram", "name": "IG", "url": "https://"}, "url must start with http:// or https://"},
		{map[string]any{"platform": "instagram", "name": strings.Repeat("n", 121)}, "name is required"},
		{map[string]any{"platform": "instagram", "name": "IG", "handle": strings.Repeat("h", 201)}, "handle must be at most 200 characters"},
	} {
		if code, b := e.do(t, "POST", "/api/social-accounts", c.body); code != 400 || !strings.Contains(string(b), c.msg) {
			t.Fatalf("%v: %d %s", c.body, code, b)
		}
	}

	code, b := e.do(t, "POST", "/api/social-accounts", map[string]any{
		"platform": "instagram", "name": " Merek IG ", "handle": "@merek", "url": "https://instagram.com/merek", "personaId": brand})
	if code != 201 {
		t.Fatalf("create %d %s", code, b)
	}
	var ig socialResp
	if err := json.Unmarshal(b, &ig); err != nil || ig.ID == "" || ig.Platform != "instagram" || ig.Name != "Merek IG" ||
		ig.Handle != "@merek" || ig.URL != "https://instagram.com/merek" || ig.PersonaID != brand || ig.PersonaName != "Merek" || ig.Connected {
		t.Fatalf("created %s", b)
	}
	if !waitEvent(ch, "social", func(d json.RawMessage) bool { return strings.Contains(string(d), ig.ID) }) {
		t.Fatal("no social event")
	}
	if code, b := e.do(t, "POST", "/api/social-accounts", map[string]any{"platform": "tiktok", "name": "TT"}); code != 201 {
		t.Fatalf("create tiktok %d %s", code, b)
	}
	list, _ := e.socialList(t)
	if len(list) != 2 || list[0].Platform != "instagram" || list[1].Platform != "tiktok" || list[1].PersonaID != "" || list[1].PersonaName != "" {
		t.Fatalf("list %+v", list)
	}

	// Update.
	code, b = e.do(t, "PUT", "/api/social-accounts/"+ig.ID, map[string]any{"name": "Baru", "handle": "", "url": "", "personaId": ""})
	if code != 200 {
		t.Fatalf("put %d %s", code, b)
	}
	var up socialResp
	if err := json.Unmarshal(b, &up); err != nil || up.Name != "Baru" || up.Handle != "" || up.PersonaID != "" || up.Platform != "instagram" {
		t.Fatalf("updated %s", b)
	}
	for _, c := range []struct {
		body map[string]any
		code int
	}{
		{map[string]any{"name": ""}, 400},
		{map[string]any{"name": "X", "personaId": "nope"}, 400},
		{map[string]any{"name": "X", "url": "ftp://x"}, 400},
	} {
		if code, b := e.do(t, "PUT", "/api/social-accounts/"+ig.ID, c.body); code != c.code {
			t.Fatalf("put %v: %d %s", c.body, code, b)
		}
	}
	if code, _ := e.do(t, "PUT", "/api/social-accounts/nope", map[string]any{"name": "X"}); code != 404 {
		t.Fatalf("put unknown %d", code)
	}

	// For YouTube the name follows the channel: an update ignores it, and
	// an empty one is fine.
	e.setYTClient(t)
	yt := e.seedYTAccount(t, testChannelTitle, "UC123", "")
	code, b = e.do(t, "PUT", "/api/social-accounts/"+yt, map[string]any{"name": "", "personaId": brand, "handle": "@kanal"})
	if code != 200 {
		t.Fatalf("put youtube %d %s", code, b)
	}
	var ytUp socialResp
	if err := json.Unmarshal(b, &ytUp); err != nil || ytUp.Name != testChannelTitle || ytUp.PersonaID != brand || ytUp.Handle != "@kanal" || !ytUp.Connected || ytUp.ExternalID != "UC123" {
		t.Fatalf("youtube updated %s", b)
	}

	// Delete.
	if code, _ := e.do(t, "DELETE", "/api/social-accounts/"+ig.ID, nil); code != 204 {
		t.Fatalf("delete %d", code)
	}
	if code, _ := e.do(t, "DELETE", "/api/social-accounts/"+ig.ID, nil); code != 404 {
		t.Fatalf("delete again %d", code)
	}
	if code, _ := e.do(t, "DELETE", "/api/social-accounts/"+yt, nil); code != 204 {
		t.Fatalf("delete youtube %d", code)
	}
	if _, ok := e.readToken(t, "youtube-token:"+yt); ok {
		t.Fatal("youtube token kept")
	}
	if list, _ := e.socialList(t); len(list) != 1 || list[0].Platform != "tiktok" {
		t.Fatalf("after delete %+v", list)
	}
	if l := logs.String(); strings.Contains(l, testRefresh) || strings.Contains(l, testClientSecret) {
		t.Fatalf("log leaks: %s", l)
	}
}

// The list never carries a secret, even with a connected channel.
func TestSocialAccountsNoSecrets(t *testing.T) {
	e := ytEnv(t, newFakeGoogle(t))
	ch, cancel := e.srv.events.subscribe()
	defer cancel()
	e.seedYTToken(t)
	e.srv.publishYouTubeStatus(context.Background())
	_, body := e.socialList(t)
	if strings.Contains(body, testRefresh) || strings.Contains(body, testClientSecret) || strings.Contains(strings.ToLower(body), "token") {
		t.Fatalf("list %s", body)
	}
	if !waitEvent(ch, "social", func(d json.RawMessage) bool {
		s := string(d)
		if strings.Contains(s, testRefresh) || strings.Contains(s, testClientSecret) {
			t.Fatalf("secret in event %s", s)
		}
		return strings.Contains(s, `"connected":true`)
	}) {
		t.Fatal("no social event")
	}
}

func TestPersonaIncludesSocialAccounts(t *testing.T) {
	e := ytEnv(t, newFakeGoogle(t))
	ctx := context.Background()
	brand := e.persona(t, "Merek")
	other := e.persona(t, "Lain")
	e.setYTClient(t)
	yt := e.seedYTAccount(t, "Kanal", "UC1", brand)
	ig, _ := e.st.CreateSocialAccount(ctx, store.SocialAccount{Platform: "instagram", Name: "IG", PersonaID: brand})
	_, _ = e.st.CreateSocialAccount(ctx, store.SocialAccount{Platform: "tiktok", Name: "TT", PersonaID: other})
	code, b := e.do(t, "GET", "/api/personas/"+brand, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	var p struct {
		ID             string       `json:"id"`
		Name           string       `json:"name"`
		SocialAccounts []socialResp `json:"socialAccounts"`
	}
	if err := json.Unmarshal(b, &p); err != nil || p.ID != brand || p.Name != "Merek" || len(p.SocialAccounts) != 2 ||
		p.SocialAccounts[0].ID != yt || !p.SocialAccounts[0].Connected || p.SocialAccounts[1].ID != ig.ID {
		t.Fatalf("persona %s", b)
	}
	if strings.Contains(string(b), testRefresh) {
		t.Fatalf("secret in persona %s", b)
	}
	// A brand with none has an empty list, not null.
	_, b = e.do(t, "GET", "/api/personas/"+e.persona(t, "Kosong"), nil)
	if !strings.Contains(string(b), `"socialAccounts":[]`) {
		t.Fatalf("empty persona %s", b)
	}
}
