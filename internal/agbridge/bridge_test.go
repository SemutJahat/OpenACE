package agbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

type fakeSealer struct{}

// xor scrambles the payload so sealed bytes never contain the plain text.
func xor(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = c ^ 0x5a
	}
	return out
}

func (fakeSealer) Seal(b []byte) ([]byte, error) { return append([]byte("SEALED:"), xor(b)...), nil }
func (fakeSealer) Open(b []byte) ([]byte, error) {
	const p = "SEALED:"
	if len(b) < len(p) || string(b[:len(p)]) != p {
		return nil, os.ErrInvalid
	}
	return xor(b[len(p):]), nil
}

func startTest(t *testing.T) *Bridge {
	t.Helper()
	b, err := Start(context.Background(), Options{Home: filepath.Join(t.TempDir(), "ab"), Sealer: fakeSealer{}, manifestURL: offlineURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b
}

func do(h http.Handler, method, path, auth string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandlerNeedsKey(t *testing.T) {
	b := startTest(t)
	h := b.Handler()
	w := do(h, "POST", "/bridge/v1/responses", "")
	if w.Code != 401 || w.Body.String() != `{"error":{"message":"missing or invalid bridge key"}}` {
		t.Fatalf("no key: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/bridge/v1/responses", "Bearer wrong"); w.Code != 401 {
		t.Fatalf("wrong key: %d", w.Code)
	}
	w = do(h, "POST", "/bridge/v1/responses", "Bearer "+b.Key())
	if w.Code != 501 || w.Body.String() != `{"error":{"type":"server_error","code":"not_implemented","message":"not implemented"}}` {
		t.Fatalf("responses: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/bridge/v1/images/generations", "Bearer "+b.Key()); w.Code != 501 {
		t.Fatalf("images: %d", w.Code)
	}
	if w := do(h, "POST", "/bridge/v1/other", "Bearer "+b.Key()); w.Code != 404 {
		t.Fatalf("other: %d", w.Code)
	}
	if w := do(h, "POST", "/elsewhere", "Bearer "+b.Key()); w.Code != 404 {
		t.Fatalf("outside: %d", w.Code)
	}
}

func TestKeyIsRandomPerStart(t *testing.T) {
	a, b := startTest(t), startTest(t)
	re := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if !re.MatchString(a.Key()) || !re.MatchString(b.Key()) || a.Key() == b.Key() {
		t.Fatalf("keys: %q %q", a.Key(), b.Key())
	}
}

func TestStartCreatesHome(t *testing.T) {
	b := startTest(t)
	for _, d := range []string{b.opts.Home, filepath.Join(b.opts.Home, "accounts")} {
		st, err := os.Stat(d)
		if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
			t.Fatalf("%s: %v %v", d, st, err)
		}
	}
}

func TestStartRequiresSealer(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ab")
	if _, err := Start(context.Background(), Options{Home: home}); err == nil {
		t.Fatal("Start without a Sealer must fail")
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("home must not be created on failure")
	}
}
