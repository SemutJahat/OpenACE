package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"openace/internal/tools/apifault"
)

// fault is a provider error that says what it means for the account.
type fault struct {
	kind apifault.Kind
	msg  string
}

func (f fault) Error() string               { return f.msg }
func (f fault) AccountFault() apifault.Kind { return f.kind }

// addAccount stores an account straight in the store, sealed.
func (e *testEnv) addAccount(t *testing.T, provider, label, key string) string {
	t.Helper()
	sealed, err := e.srv.cfg.Secrets.Seal([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.st.CreateAccount(context.Background(), provider, label, sealed)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID
}

// clock pins the pool's time; advance moves it.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func pinClock(e *testEnv) *clock {
	c := &clock{t: time.Date(2026, 11, 27, 14, 0, 0, 0, time.UTC)}
	e.srv.accounts.now = c.now
	return c
}

// answers runs WithAccount with a call that answers per key from m (nil:
// success) and returns the keys tried in order.
func answers(t *testing.T, e *testEnv, provider, use string, m map[string]error) ([]string, error) {
	t.Helper()
	var tried []string
	err := e.srv.WithAccount(context.Background(), provider, use, func(key string) error {
		tried = append(tried, key)
		return m[key]
	})
	return tried, err
}

func TestWithAccountFailsOverOnRateLimit(t *testing.T) {
	e := secretsEnv(t)
	c := pinClock(e)
	a := e.addAccount(t, "gemini", "A", "key-a")
	e.addAccount(t, "gemini", "B", "key-b")
	tried, err := answers(t, e, "gemini", useImage, map[string]error{"key-a": fault{apifault.Rate, "Gemini replied 429: slow down"}})
	if err != nil || strings.Join(tried, ",") != "key-a,key-b" {
		t.Fatalf("tried %v err %v", tried, err)
	}
	r, ok := e.srv.accounts.resting(a, useImage)
	if !ok || r.Kind != apifault.Rate || !r.Until.Equal(c.t.Add(time.Minute)) || r.Message != "Gemini replied 429: slow down" {
		t.Fatalf("rest %+v %v", r, ok)
	}
	// The next call skips A until its rest is over.
	if tried, _ := answers(t, e, "gemini", useImage, nil); strings.Join(tried, ",") != "key-b" {
		t.Fatalf("second call tried %v", tried)
	}
	c.advance(time.Minute + time.Second)
	if tried, _ := answers(t, e, "gemini", useImage, nil); strings.Join(tried, ",") != "key-a" {
		t.Fatalf("after the rest tried %v", tried)
	}
}

func TestWithAccountQuotaRestsAnHour(t *testing.T) {
	e := secretsEnv(t)
	c := pinClock(e)
	a := e.addAccount(t, "gemini", "A", "key-a")
	e.addAccount(t, "gemini", "B", "key-b")
	answers(t, e, "gemini", useTTS, map[string]error{"key-a": fault{apifault.Quota, "daily quota"}})
	if r, ok := e.srv.accounts.resting(a, useTTS); !ok || r.Kind != apifault.Quota || !r.Until.Equal(c.t.Add(time.Hour)) {
		t.Fatalf("rest %+v %v", r, ok)
	}
	c.advance(59 * time.Minute)
	if _, ok := e.srv.accounts.resting(a, useTTS); !ok {
		t.Fatal("rest over too soon")
	}
}

func TestWithAccountRefusedIsPerUse(t *testing.T) {
	e := secretsEnv(t)
	c := pinClock(e)
	a := e.addAccount(t, "gemini", "A", "key-a")
	e.addAccount(t, "gemini", "B", "key-b")
	answers(t, e, "gemini", useImage, map[string]error{"key-a": fault{apifault.Refused, "the Gemini key was rejected"}})
	r, ok := e.srv.accounts.resting(a, useImage)
	if !ok || r.Kind != apifault.Refused || !r.Until.IsZero() {
		t.Fatalf("rest %+v %v", r, ok)
	}
	// Refused stays until the key is replaced, however long it waits.
	c.advance(48 * time.Hour)
	if _, ok := e.srv.accounts.resting(a, useImage); !ok {
		t.Fatal("refused rest ended by itself")
	}
	// Another use still tries A first.
	if tried, _ := answers(t, e, "gemini", useTTS, nil); strings.Join(tried, ",") != "key-a" {
		t.Fatalf("tts tried %v", tried)
	}
	e.srv.accounts.forget(a)
	if _, ok := e.srv.accounts.resting(a, useImage); ok {
		t.Fatal("forget kept the rest")
	}
}

func TestWithAccountNoFailoverOnOtherErrors(t *testing.T) {
	e := secretsEnv(t)
	a := e.addAccount(t, "gemini", "A", "key-a")
	e.addAccount(t, "gemini", "B", "key-b")
	for _, bad := range []error{fault{apifault.None, "Gemini replied 400: bad prompt"}, errors.New("network down"), context.DeadlineExceeded} {
		tried, err := answers(t, e, "gemini", useImage, map[string]error{"key-a": bad})
		if !errors.Is(err, bad) || strings.Join(tried, ",") != "key-a" {
			t.Fatalf("%v: tried %v err %v", bad, tried, err)
		}
	}
	if _, ok := e.srv.accounts.resting(a, useImage); ok {
		t.Fatal("rested on a non-account error")
	}
}

func TestWithAccountLastFaultIsReturned(t *testing.T) {
	e := secretsEnv(t)
	e.addAccount(t, "gemini", "A", "key-a")
	f := fault{apifault.Rate, "Gemini replied 429: slow down"}
	tried, err := answers(t, e, "gemini", useImage, map[string]error{"key-a": f})
	if err != f || len(tried) != 1 {
		t.Fatalf("tried %v err %v", tried, err)
	}
	e.addAccount(t, "gemini", "B", "key-b")
	f2 := fault{apifault.Quota, "daily quota"}
	tried, err = answers(t, e, "gemini", useImage, map[string]error{"key-b": f2})
	if err != f2 || strings.Join(tried, ",") != "key-b" {
		t.Fatalf("tried %v err %v", tried, err)
	}
}

func TestWithAccountAllResting(t *testing.T) {
	e := secretsEnv(t)
	c := pinClock(e)
	a := e.addAccount(t, "gemini", "A", "key-a")
	answers(t, e, "gemini", useImage, map[string]error{"key-a": fault{apifault.Rate, "slow"}})
	c.advance(18 * time.Second)
	tried, err := answers(t, e, "gemini", useImage, nil)
	if len(tried) != 0 || err == nil || err.Error() != "the gemini account is resting after hitting its limit; it is free again in 42s" {
		t.Fatalf("tried %v err %v", tried, err)
	}
	b := e.addAccount(t, "gemini", "B", "key-b")
	e.addAccount(t, "gemini", "C", "key-c")
	answers(t, e, "gemini", useImage, map[string]error{"key-b": fault{apifault.Quota, "q"}, "key-c": fault{apifault.Refused, "r"}})
	_, err = answers(t, e, "gemini", useImage, nil)
	if err == nil || err.Error() != "all 3 gemini accounts are resting after hitting their limit; the next is free in 42s" {
		t.Fatalf("err %v", err)
	}
	c.advance(43 * time.Second)
	e.srv.accounts.rest(a, useImage, apifault.Quota, "q")
	_, err = answers(t, e, "gemini", useImage, nil)
	if err == nil || err.Error() != "all 3 gemini accounts are resting after hitting their limit; the next is free in 60m" {
		t.Fatalf("err %v", err)
	}
	e.srv.accounts.forget(b)
	if tried, _ := answers(t, e, "gemini", useImage, nil); strings.Join(tried, ",") != "key-b" {
		t.Fatalf("after forget tried %v", tried)
	}
}

func TestWithAccountAllRefused(t *testing.T) {
	e := secretsEnv(t)
	e.addAccount(t, "openai", "A", "key-a")
	answers(t, e, "openai", useImage, map[string]error{"key-a": fault{apifault.Refused, "r"}})
	if _, err := answers(t, e, "openai", useImage, nil); err == nil || err.Error() != "the openai key was refused; replace it on the Service keys page" {
		t.Fatalf("err %v", err)
	}
	e.addAccount(t, "openai", "B", "key-b")
	answers(t, e, "openai", useImage, map[string]error{"key-b": fault{apifault.Refused, "r"}})
	if _, err := answers(t, e, "openai", useImage, nil); err == nil || err.Error() != "every openai key was refused; replace them on the Service keys page" {
		t.Fatalf("err %v", err)
	}
}

func TestWithAccountNoAccountOrCancelled(t *testing.T) {
	e := secretsEnv(t)
	if _, err := answers(t, e, "gemini", useImage, nil); !errors.Is(err, ErrNoCredential) || err.Error() != "the gemini key is not set on the Service keys page" {
		t.Fatalf("err %v", err)
	}
	e.addAccount(t, "gemini", "A", "key-a")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := e.srv.WithAccount(ctx, "gemini", useImage, func(string) error { called = true; return nil })
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("err %v called %v", err, called)
	}
}

// An account deleted after a fault is never tried.
func TestWithAccountSkipsDeletedAccount(t *testing.T) {
	e := secretsEnv(t)
	e.addAccount(t, "gemini", "A", "key-a")
	b := e.addAccount(t, "gemini", "B", "key-b")
	var tried []string
	err := e.srv.WithAccount(context.Background(), "gemini", useImage, func(key string) error {
		tried = append(tried, key)
		if key == "key-a" {
			if err := e.st.DeleteAccount(context.Background(), "gemini", b); err != nil {
				t.Fatal(err)
			}
			return fault{apifault.Rate, "slow"}
		}
		return nil
	})
	if strings.Join(tried, ",") != "key-a" || err == nil {
		t.Fatalf("tried %v err %v", tried, err)
	}
}

func TestCredentialSkipsRestingAccount(t *testing.T) {
	e := secretsEnv(t)
	a := e.addAccount(t, "gemini", "A", "key-a")
	e.addAccount(t, "gemini", "B", "key-b")
	if k, err := e.srv.Credential(context.Background(), "gemini"); err != nil || k != "key-a" {
		t.Fatalf("%q %v", k, err)
	}
	e.srv.accounts.rest(a, useSTT, apifault.Rate, "slow")
	if k, err := e.srv.Credential(context.Background(), "gemini"); err != nil || k != "key-b" {
		t.Fatalf("%q %v", k, err)
	}
	e.srv.accounts.rest(e.addAccount(t, "openai", "O", "key-o"), useImage, apifault.Refused, "r")
	// Every account resting: the first is still returned.
	if k, err := e.srv.Credential(context.Background(), "openai"); err != nil || k != "key-o" {
		t.Fatalf("%q %v", k, err)
	}
}

// A call that started with the old key and fails after the key was
// replaced does not rest the account: its new key is untried.
func TestWithAccountReplacedMidCallNotRested(t *testing.T) {
	e := secretsEnv(t)
	id := e.addAccount(t, "gemini", "A", "k1")
	err := e.srv.WithAccount(context.Background(), "gemini", useImage, func(key string) error {
		e.srv.accounts.forget(id) // the owner replaces the key meanwhile
		return fault{apifault.Refused, "refused"}
	})
	if err == nil {
		t.Fatal("want the fault back")
	}
	if r := e.srv.accounts.activeRests(id); len(r) != 0 {
		t.Fatalf("rested after replace: %v", r)
	}
}
