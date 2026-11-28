package agbridge

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestLoginSlotFreedWhenNobodyWaits(t *testing.T) {
	f := newLoginFixture(t)
	f.b.opts.loginTimeout = 50 * time.Millisecond
	st := f.start(t, "")
	get(t, f.callbackURL()+"?state="+f.state(t, st)+"&code=c1")
	time.Sleep(200 * time.Millisecond)
	st2, err := f.b.StartLogin(context.Background(), "")
	if err != nil {
		t.Fatalf("callback case: %v", err)
	}
	// Same through a pasted code.
	if err := f.b.SubmitLoginCode(st2.ID, "c2"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := f.b.StartLogin(context.Background(), ""); err != nil {
		t.Fatalf("paste case: %v", err)
	}
}

func TestCancelDropsPendingCode(t *testing.T) {
	f := newLoginFixture(t)
	st := f.start(t, "")
	base := f.callbackURL()
	addr := base[len("http://") : len(base)-len("/oauth-callback")]
	get(t, base+"?state="+f.state(t, st)+"&code=c1")
	if err := f.b.CancelLogin(st.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := wait(t, f, st.ID); !errors.Is(err, ErrLoginCancelled) {
		t.Fatalf("err = %v", err)
	}
	if accts, _ := f.b.loadAccounts(); len(accts) != 0 {
		t.Errorf("account saved after cancel: %v", accts)
	}
	f.mu.Lock()
	n := len(f.forms)
	f.mu.Unlock()
	if n != 0 {
		t.Error("code was exchanged after cancel")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port busy after cancel: %v", err)
	}
	ln.Close()
}

func TestPasteForms(t *testing.T) {
	f := newLoginFixture(t)
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	f.b.opts.callbackAddr = hold.Addr().String()

	st := f.start(t, "")
	if err := f.b.SubmitLoginCode(st.ID, "4%2F0Abc-d"); err != nil {
		t.Fatal(err)
	}
	if _, err := wait(t, f, st.ID); err != nil {
		t.Fatal(err)
	}
	if f.forms[0].Get("code") != "4/0Abc-d" {
		t.Errorf("code = %q", f.forms[0].Get("code"))
	}

	st = f.start(t, "")
	link := "127.0.0.1:51121/oauth-callback?state=" + f.state(t, st) + "&code=4%2F0Xyz"
	if err := f.b.SubmitLoginCode(st.ID, link); err != nil {
		t.Fatal(err)
	}
	if _, err := wait(t, f, st.ID); err != nil {
		t.Fatal(err)
	}
	if f.forms[1].Get("code") != "4/0Xyz" {
		t.Errorf("code = %q", f.forms[1].Get("code"))
	}
}
