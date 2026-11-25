package desktop

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openace/internal/server"
)

// fakeRunner is a server that only holds its listener.
type fakeRunner struct {
	ln    net.Listener
	home  string
	busy  atomic.Int32
	stops atomic.Int32
	// gate, when not nil, makes Stop wait until it is closed.
	gate chan struct{}
	// busyGate, when not nil, makes Busy signal busyIn, then wait until
	// busyGate is closed.
	busyGate, busyIn chan struct{}
	done             chan error
}

func (r *fakeRunner) URL() string { return "http://" + r.ln.Addr().String() + "/" }
func (r *fakeRunner) Busy() int {
	if r.busyGate != nil {
		r.busyIn <- struct{}{}
		<-r.busyGate
	}
	return int(r.busy.Load())
}
func (r *fakeRunner) Done() <-chan error { return r.done }
func (r *fakeRunner) Stop() error {
	if r.gate != nil {
		<-r.gate
	}
	if r.stops.Add(1) == 1 {
		r.ln.Close()
	}
	return nil
}

// fakeStarter records every Start, with the OPENACE_HOME it saw.
type fakeStarter struct {
	mu      sync.Mutex
	runners []*fakeRunner
	// fail maps an OPENACE_HOME to the error Start returns for it.
	fail map[string]error
}

func (f *fakeStarter) start(_ context.Context, ln net.Listener) (Runner, error) {
	home := os.Getenv("OPENACE_HOME")
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail[home]; err != nil {
		return nil, err
	}
	r := &fakeRunner{ln: ln, home: home, done: make(chan error)}
	f.runners = append(f.runners, r)
	return r, nil
}

func (f *fakeStarter) all() []*fakeRunner {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*fakeRunner(nil), f.runners...)
}

// reloads records the URLs the window was reloaded with.
type reloads struct {
	mu   sync.Mutex
	urls []string
}

func (r *reloads) reload(url string) {
	r.mu.Lock()
	r.urls = append(r.urls, url)
	r.mu.Unlock()
}

func (r *reloads) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.urls...)
}

// newController returns a Controller whose app.json holds cfg, with fakes for
// starting servers and reloading the window. OPENACE_HOME is restored after
// the test.
func newController(t *testing.T, cfg AppConfig) (*Controller, *fakeStarter, *reloads) {
	t.Helper()
	t.Setenv("OPENACE_HOME", "")
	path := filepath.Join(t.TempDir(), "app.json")
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	f := &fakeStarter{fail: map[string]error{}}
	rl := &reloads{}
	c := &Controller{ConfigPath: path, Start: f.start, Reload: rl.reload, RestartDelay: time.Millisecond}
	t.Cleanup(func() {
		c.wait()
		c.Stop()
	})
	return c, f, rl
}

func launch(t *testing.T, c *Controller) Runner {
	t.Helper()
	r, err := c.Launch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func loadConfig(t *testing.T, c *Controller) AppConfig {
	t.Helper()
	cfg, err := LoadConfig(c.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func port(t *testing.T, r Runner) string {
	t.Helper()
	_, p, err := net.SplitHostPort(strings.TrimSuffix(strings.TrimPrefix(r.URL(), "http://"), "/"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestControllerSavesPort(t *testing.T) {
	taken := heldPort(t)
	c, _, _ := newController(t, AppConfig{Home: t.TempDir(), Port: taken})
	r := launch(t, c)
	got := loadConfig(t, c).Port
	if got == taken || got == 0 {
		t.Fatalf("saved port = %d, want the port used instead of %d", got, taken)
	}
	if p := port(t, r); p != strconv.Itoa(got) {
		t.Fatalf("server on port %s, saved %d", p, got)
	}
}

func TestControllerSetsHome(t *testing.T) {
	home := t.TempDir()
	c, f, _ := newController(t, AppConfig{Home: home, Port: freePort(t)})
	launch(t, c)
	rs := f.all()
	if len(rs) != 1 {
		t.Fatalf("%d starts, want 1", len(rs))
	}
	if rs[0].home != home {
		t.Fatalf("Start saw OPENACE_HOME %q, want %q", rs[0].home, home)
	}
}

func TestControllerClosesListenerWhenStartFails(t *testing.T) {
	home := t.TempDir()
	p := freePort(t)
	c, f, _ := newController(t, AppConfig{Home: home, Port: p})
	f.fail[home] = errors.New("boom")
	if _, err := c.Launch(context.Background()); err == nil || err.Error() != "boom" {
		t.Fatalf("Launch err = %v, want boom", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
	if err != nil {
		t.Fatalf("port %d still held after a failed Start: %v", p, err)
	}
	ln.Close()
}

func TestUseHomeRefusedWhileBusy(t *testing.T) {
	old := t.TempDir()
	c, f, rl := newController(t, AppConfig{Home: old, Port: freePort(t)})
	launch(t, c)
	first := f.all()[0]
	first.busy.Store(1)
	if err := c.UseHome(t.TempDir()); !errors.Is(err, ErrBusy) {
		t.Fatalf("UseHome err = %v, want ErrBusy", err)
	}
	if ErrBusy.Error() != "masih ada tugas berjalan" {
		t.Fatalf("ErrBusy = %q", ErrBusy)
	}
	c.wait()
	if h := loadConfig(t, c).Home; h != old {
		t.Fatalf("config home = %q, want unchanged %q", h, old)
	}
	if n := first.stops.Load(); n != 0 {
		t.Fatalf("Stop called %d times, want 0", n)
	}
	if len(f.all()) != 1 || len(rl.all()) != 0 {
		t.Fatal("a refused UseHome must not restart or reload")
	}
}

func TestUseHomeRestarts(t *testing.T) {
	old, next := t.TempDir(), t.TempDir()
	c, f, rl := newController(t, AppConfig{Home: old, Port: freePort(t)})
	r := launch(t, c)
	wantPort := port(t, r)
	if err := c.UseHome(next); err != nil {
		t.Fatal(err)
	}
	// app.json is saved before UseHome returns, so the handler's answer
	// means the choice is kept.
	if h := loadConfig(t, c).Home; h != next {
		t.Fatalf("config home right after UseHome = %q, want %q", h, next)
	}
	c.wait()
	rs := f.all()
	if len(rs) != 2 {
		t.Fatalf("%d starts, want 2", len(rs))
	}
	if n := rs[0].stops.Load(); n != 1 {
		t.Fatalf("old server stopped %d times, want 1", n)
	}
	if rs[1].home != next {
		t.Fatalf("new server saw OPENACE_HOME %q, want %q", rs[1].home, next)
	}
	if p := port(t, rs[1]); p != wantPort {
		t.Fatalf("new server on port %s, want the same %s", p, wantPort)
	}
	if got := rl.all(); len(got) != 1 || got[0] != rs[1].URL() {
		t.Fatalf("reloads = %v, want [%s]", got, rs[1].URL())
	}
	if c.URL() != rs[1].URL() {
		t.Fatalf("URL() = %s, want the new server's", c.URL())
	}
	if h := loadConfig(t, c).Home; h != next {
		t.Fatalf("config home = %q, want %q", h, next)
	}
}

func TestUseHomeRollsBack(t *testing.T) {
	old, next := t.TempDir(), t.TempDir()
	c, f, rl := newController(t, AppConfig{Home: old, Port: freePort(t)})
	launch(t, c)
	f.fail[next] = errors.New("boom")
	failed := make(chan error, 1)
	c.OnRestartError = func(err error) { failed <- err }
	if err := c.UseHome(next); err != nil {
		t.Fatal(err)
	}
	c.wait()
	select {
	case err := <-failed:
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("OnRestartError got %v, want boom", err)
		}
	default:
		t.Fatal("OnRestartError was not called")
	}
	rs := f.all()
	if len(rs) != 2 || rs[0].stops.Load() != 1 {
		t.Fatalf("want the old server stopped and started again, got %d starts", len(rs))
	}
	if rs[1].home != old {
		t.Fatalf("restarted server saw OPENACE_HOME %q, want old %q", rs[1].home, old)
	}
	if h := loadConfig(t, c).Home; h != old {
		t.Fatalf("config home = %q, want old %q", h, old)
	}
	if got := os.Getenv("OPENACE_HOME"); got != old {
		t.Fatalf("OPENACE_HOME = %q, want old %q", got, old)
	}
	if got := rl.all(); len(got) != 1 || got[0] != rs[1].URL() {
		t.Fatalf("reloads = %v, want [%s]", got, rs[1].URL())
	}
	if c.Switching() {
		t.Fatal("Switching() = true after the rollback")
	}
}

// TestUseHomeReturnsBeforeRestart: POST /api/setup/home calls UseHome from
// a handler of the very server it restarts, so UseHome must answer first
// and restart afterwards.
func TestUseHomeReturnsBeforeRestart(t *testing.T) {
	old, next := t.TempDir(), t.TempDir()
	c, f, _ := newController(t, AppConfig{Home: old, Port: freePort(t)})
	launch(t, c)
	first := f.all()[0]
	gate := make(chan struct{})
	first.gate = gate
	returned := make(chan error, 1)
	go func() { returned <- c.UseHome(next) }()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		close(gate)
		t.Fatal("UseHome waited for the restart")
	}
	if n := first.stops.Load(); n != 0 || len(f.all()) != 1 {
		t.Fatalf("restart happened before UseHome returned (stops %d, starts %d)", n, len(f.all()))
	}
	if !c.Switching() {
		t.Fatal("Switching() = false while the restart is pending")
	}
	// A second switch while this one is pending is refused.
	if err := c.UseHome(t.TempDir()); err == nil {
		t.Fatal("second UseHome during a switch should fail")
	}
	close(gate)
	c.wait()
	rs := f.all()
	if first.stops.Load() != 1 || len(rs) != 2 || rs[1].home != next {
		t.Fatalf("restart did not run: stops %d, starts %d", first.stops.Load(), len(rs))
	}
	if c.Switching() {
		t.Fatal("Switching() = true after the restart")
	}
}

// TestUseHomeDoesNotHoldLockDuringIO: while UseHome reads Busy (the
// database), the Controller's other methods, such as the quit check's
// Busy on the main thread, must not wait for it.
func TestUseHomeDoesNotHoldLockDuringIO(t *testing.T) {
	c, f, _ := newController(t, AppConfig{Home: t.TempDir(), Port: freePort(t)})
	launch(t, c)
	first := f.all()[0]
	gate := make(chan struct{})
	first.busyGate, first.busyIn = gate, make(chan struct{}, 8)
	returned := make(chan error, 1)
	go func() { returned <- c.UseHome(t.TempDir()) }()
	<-first.busyIn // UseHome is inside Busy
	got := make(chan int, 1)
	go func() { got <- c.Port() }()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		close(gate)
		t.Fatal("Port() waited for UseHome's Busy call")
	}
	if err := c.UseHome(t.TempDir()); err == nil {
		t.Fatal("a second UseHome while the first is checking should fail")
	}
	close(gate)
	if err := <-returned; err != nil {
		t.Fatal(err)
	}
}

// TestStopCancelsPendingSwitch: quitting while a switch waits stops the
// server and starts nothing new.
func TestStopCancelsPendingSwitch(t *testing.T) {
	c, f, rl := newController(t, AppConfig{Home: t.TempDir(), Port: freePort(t)})
	// Long enough that Stop always comes first; Stop ends the wait.
	c.RestartDelay = 10 * time.Second
	launch(t, c)
	next := t.TempDir()
	if err := c.UseHome(next); err != nil {
		t.Fatal(err)
	}
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan struct{})
	go func() { c.wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		t.Fatal("the pending switch kept waiting after Stop")
	}
	rs := f.all()
	if len(rs) != 1 || rs[0].stops.Load() != 1 || len(rl.all()) != 0 {
		t.Fatalf("starts %d, stops %d, reloads %d; want 1, 1, 0", len(rs), rs[0].stops.Load(), len(rl.all()))
	}
	if c.Busy() != 0 {
		t.Fatal("Busy after Stop should be 0")
	}
	// The choice stays saved for the next launch.
	if h := loadConfig(t, c).Home; h != next {
		t.Fatalf("config home = %q, want %q", h, next)
	}
}

func TestPickFolder(t *testing.T) {
	c := &Controller{Pick: func() (string, error) { return "/tmp/picked", nil }}
	got, err := c.PickFolder(context.Background())
	if err != nil || got != "/tmp/picked" {
		t.Fatalf("PickFolder = %q, %v", got, err)
	}
}

var _ server.Desktop = (*Controller)(nil)

func TestLaunchConfigSetsCorruptFileAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := launchConfig(path); cfg != (AppConfig{}) {
		t.Fatalf("launchConfig = %+v, want the zero config", cfg)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("corrupt app.json still in place: %v", err)
	}
	b, err := os.ReadFile(path + ".bad")
	if err != nil || string(b) != "{not json" {
		t.Fatalf("app.json.bad = %q, %v; want the corrupt content kept", b, err)
	}
	// The next save writes a fresh app.json that loads again.
	if err := SaveConfig(path, AppConfig{Port: 7900}); err != nil {
		t.Fatal(err)
	}
	if cfg := launchConfig(path); cfg.Port != 7900 {
		t.Fatalf("launchConfig after save = %+v", cfg)
	}
}

func TestLaunchConfigReadsGoodFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	want := AppConfig{Home: "/x", Port: 7901}
	if err := SaveConfig(path, want); err != nil {
		t.Fatal(err)
	}
	if got := launchConfig(path); got != want {
		t.Fatalf("launchConfig = %+v, want %+v", got, want)
	}
	if _, err := os.Stat(path + ".bad"); !os.IsNotExist(err) {
		t.Fatalf("good app.json set aside: %v", err)
	}
}
