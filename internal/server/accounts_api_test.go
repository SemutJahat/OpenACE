package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"openace/internal/tools/apifault"
)

type credList []struct {
	Provider  string  `json:"provider"`
	Set       bool    `json:"set"`
	UpdatedAt *string `json:"updatedAt"`
	Accounts  []struct {
		ID         string  `json:"id"`
		Label      string  `json:"label"`
		Position   int     `json:"position"`
		UpdatedAt  string  `json:"updatedAt"`
		LastUsedAt *string `json:"lastUsedAt"`
		Rests      []struct {
			Use     string  `json:"use"`
			Kind    string  `json:"kind"`
			Until   *string `json:"until"`
			Message string  `json:"message"`
		} `json:"rests"`
	} `json:"accounts"`
}

func listCreds(t *testing.T, e *testEnv, secrets ...string) credList {
	t.Helper()
	code, body := e.do(t, "GET", "/api/credentials", nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	for _, s := range secrets {
		if strings.Contains(string(body), s) {
			t.Fatalf("key in listing: %s", body)
		}
	}
	var l credList
	if err := json.Unmarshal(body, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAccountsAPI(t *testing.T) {
	e := secretsEnv(t)
	const k1, k2, k3 = "AIza-secret-one-111", "AIza-secret-two-222", "AIza-secret-three-333"
	code, body := e.do(t, "POST", "/api/credentials/gemini/accounts", map[string]string{"label": " Main ", "value": k1})
	if code != http.StatusCreated || strings.Contains(string(body), k1) {
		t.Fatalf("add: %d %s", code, body)
	}
	var a struct {
		ID, Label string
	}
	json.Unmarshal(body, &a)
	if a.ID == "" || a.Label != "Main" {
		t.Fatalf("add body %s", body)
	}
	code, body = e.do(t, "POST", "/api/credentials/gemini/accounts", map[string]string{"label": "Project B", "value": k2})
	var b struct{ ID string }
	json.Unmarshal(body, &b)
	if code != http.StatusCreated {
		t.Fatalf("add b: %d %s", code, body)
	}
	for name, tc := range map[string]struct {
		body map[string]string
		want string
	}{
		"duplicate": {map[string]string{"label": "main", "value": k3}, "an account with this label already exists"},
		"empty":     {map[string]string{"label": "  ", "value": k3}, "label must be 1 to 60 characters"},
		"long":      {map[string]string{"label": strings.Repeat("x", 61), "value": k3}, "label must be 1 to 60 characters"},
		"no key":    {map[string]string{"label": "C", "value": " "}, "key must not be empty"},
	} {
		code, body := e.do(t, "POST", "/api/credentials/gemini/accounts", tc.body)
		if code != 400 || !strings.Contains(string(body), tc.want) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if code, _ := e.do(t, "POST", "/api/credentials/elevenlabs/accounts", map[string]string{"label": "x", "value": "y"}); code != 400 {
		t.Fatalf("unknown provider: %d", code)
	}

	l := listCreds(t, e, k1, k2)
	if l[0].Provider != "gemini" || !l[0].Set || l[0].UpdatedAt == nil || len(l[0].Accounts) != 2 ||
		l[0].Accounts[0].Label != "Main" || l[0].Accounts[1].Label != "Project B" || l[0].Accounts[1].Position != 1 {
		t.Fatalf("list %+v", l)
	}
	if l[1].Provider != "openai" || l[1].Set || len(l[1].Accounts) != 0 {
		t.Fatalf("openai %+v", l[1])
	}

	// Relabel; rename to a taken label is refused.
	if code, body := e.do(t, "PATCH", "/api/credentials/gemini/accounts/"+b.ID, map[string]string{"label": "Backup"}); code != 204 {
		t.Fatalf("relabel: %d %s", code, body)
	}
	if code, body := e.do(t, "PATCH", "/api/credentials/gemini/accounts/"+b.ID, map[string]string{"label": "MAIN"}); code != 400 || !strings.Contains(string(body), "an account with this label already exists") {
		t.Fatalf("relabel taken: %d %s", code, body)
	}
	if code, body := e.do(t, "PATCH", "/api/credentials/gemini/accounts/nope", map[string]string{"label": "x"}); code != 400 || !strings.Contains(string(body), "unknown account") {
		t.Fatalf("unknown: %d %s", code, body)
	}

	// A refused key shows in the listing; replacing the key clears it.
	e.srv.accounts.rest(a.ID, useImage, apifault.Refused, "the Gemini key was rejected")
	e.srv.accounts.rest(a.ID, useTTS, apifault.Rate, "Gemini: 429 slow")
	l = listCreds(t, e, k1, k2)
	rs := l[0].Accounts[0].Rests
	if len(rs) != 2 || rs[0].Use != "image" || rs[0].Kind != "refused" || rs[0].Until != nil || rs[0].Message != "the Gemini key was rejected" ||
		rs[1].Use != "tts" || rs[1].Kind != "rate" || rs[1].Until == nil {
		t.Fatalf("rests %+v", rs)
	}
	if code, body := e.do(t, "PATCH", "/api/credentials/gemini/accounts/"+a.ID, map[string]string{"value": k3}); code != 204 {
		t.Fatalf("replace: %d %s", code, body)
	}
	l = listCreds(t, e, k1, k2, k3)
	if len(l[0].Accounts[0].Rests) != 0 {
		t.Fatalf("rests after replace %+v", l[0].Accounts[0].Rests)
	}
	if k, _ := e.srv.Credential(context.Background(), "gemini"); k != k3 {
		t.Fatalf("key after replace %q", k)
	}

	// Reorder: the set must be exact.
	if code, body := e.do(t, "PUT", "/api/credentials/gemini/order", map[string][]string{"ids": {b.ID}}); code != 400 || !strings.Contains(string(body), "the order must list every account exactly once") {
		t.Fatalf("bad order: %d %s", code, body)
	}
	if code, body := e.do(t, "PUT", "/api/credentials/gemini/order", map[string][]string{"ids": {b.ID, a.ID}}); code != 204 {
		t.Fatalf("order: %d %s", code, body)
	}
	if k, _ := e.srv.Credential(context.Background(), "gemini"); k != k2 {
		t.Fatalf("first after reorder %q", k)
	}

	// Delete one, then the old route deletes the rest.
	if code, _ := e.do(t, "DELETE", "/api/credentials/gemini/accounts/"+b.ID, nil); code != 204 {
		t.Fatal(code)
	}
	if code, _ := e.do(t, "DELETE", "/api/credentials/gemini/accounts/"+b.ID, nil); code != 400 {
		t.Fatal(code)
	}
	if l := listCreds(t, e); len(l[0].Accounts) != 1 || l[0].Accounts[0].Label != "Main" || l[0].Accounts[0].Position != 0 {
		t.Fatalf("after delete %+v", l[0])
	}
	if code, _ := e.do(t, "DELETE", "/api/credentials/gemini", nil); code != 204 {
		t.Fatal(code)
	}
	if l := listCreds(t, e); l[0].Set || len(l[0].Accounts) != 0 {
		t.Fatalf("after delete all %+v", l[0])
	}
}

// The old PUT replaces the first account's key (or creates Default) and
// clears its rests; the Setup page keeps working.
func TestPutCredentialReplacesFirstAccount(t *testing.T) {
	e := secretsEnv(t)
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-first-key-1"}); code != 204 {
		t.Fatal(code)
	}
	l := listCreds(t, e, "AIza-first-key-1")
	if len(l[0].Accounts) != 1 || l[0].Accounts[0].Label != "Default" {
		t.Fatalf("%+v", l[0])
	}
	id := l[0].Accounts[0].ID
	e.addAccount(t, "gemini", "B", "AIza-second-key")
	e.srv.accounts.rest(id, useImage, apifault.Refused, "r")
	if code, _ := e.do(t, "PUT", "/api/credentials/gemini", map[string]string{"value": "AIza-new-first"}); code != 204 {
		t.Fatal(code)
	}
	l = listCreds(t, e, "AIza-new-first", "AIza-second-key")
	if len(l[0].Accounts) != 2 || l[0].Accounts[0].ID != id || len(l[0].Accounts[0].Rests) != 0 {
		t.Fatalf("%+v", l[0])
	}
	if k, _ := e.srv.Credential(context.Background(), "gemini"); k != "AIza-new-first" {
		t.Fatalf("key %q", k)
	}
	code, body := e.do(t, "GET", "/api/setup", nil)
	if code != 200 || !strings.Contains(string(body), `"keys":"ready"`) {
		t.Fatalf("setup %d %s", code, body)
	}
}

func TestAccountsAPINeedsSecrets(t *testing.T) {
	e := newEnv(t)
	if code, _ := e.do(t, "POST", "/api/credentials/gemini/accounts", map[string]string{"label": "a", "value": "b"}); code != 503 {
		t.Fatal(code)
	}
}
