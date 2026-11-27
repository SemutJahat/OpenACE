package desktop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"openace/internal/loginpath"
)

// ErrBusy refuses a home switch while work is running.
var ErrBusy = errors.New("tasks are still running")

// errSwitching refuses a home switch while another one is pending.
var errSwitching = errors.New("the data folder is being switched")

// errNotRunning refuses a home switch before Launch or after Stop.
var errNotRunning = errors.New("the server is not running")

// defaultRestartDelay is how long UseHome waits before restarting, so the
// HTTP answer of the request that asked for it reaches the page first.
const defaultRestartDelay = 300 * time.Millisecond

// Runner is a started server; *app.Running is one.
type Runner interface {
	URL() string
	Busy() int
	Stop() error
	Done() <-chan error
}

// Controller runs the OpenACE server inside the desktop app and is the
// server's server.Desktop: it picks folders, switches the home and refreshes
// PATH.
type Controller struct {
	// ConfigPath is the app.json file.
	ConfigPath string
	// Start starts a server serving on ln, in the home OPENACE_HOME names.
	Start func(ctx context.Context, ln net.Listener) (Runner, error)
	// Pick asks the owner for a folder; "" when cancelled.
	Pick func() (string, error)
	// Reload shows url in the app's window.
	Reload func(url string)
	// OnRestartError receives the error of a home switch that failed after
	// UseHome returned, once the old home runs again (or could not). Nil
	// logs it.
	OnRestartError func(error)
	// RestartDelay is how long UseHome waits before restarting; 0 is 300ms.
	RestartDelay time.Duration

	// switchMu is held while the server is being replaced or stopped.
	switchMu sync.Mutex
	// mu guards the fields below.
	mu        sync.Mutex
	ctx       context.Context
	run       Runner
	port      int
	switching bool
	stopped   bool
	// stopCh is closed by Stop, so a pending switch stops waiting.
	stopCh  chan struct{}
	pending sync.WaitGroup
}

// Launch reads app.json, points OPENACE_HOME at its home when it names one,
// and starts the server on its port, or on a free one when that is taken,
// which is then saved. An unreadable app.json is set aside and the defaults
// are used, so a broken file does not keep the app from opening.
func (c *Controller) Launch(ctx context.Context) (Runner, error) {
	cfg := launchConfig(c.ConfigPath)
	if cfg.Home != "" {
		if err := os.Setenv("OPENACE_HOME", cfg.Home); err != nil {
			return nil, err
		}
	}
	r, port, err := c.serve(ctx, cfg.Port)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.ctx, c.run, c.port, c.stopped = ctx, r, port, false
	c.stopCh = make(chan struct{})
	c.mu.Unlock()
	return r, nil
}

// launchConfig is the config at path or, when it cannot be read, the zero
// config; the unreadable file is then renamed to <path>.bad so it is kept
// for the owner but no longer read.
func launchConfig(path string) AppConfig {
	cfg, err := LoadConfig(path)
	if err == nil {
		return cfg
	}
	log.Printf("openace: cannot read app.json, using default settings: %v", err)
	if rerr := os.Rename(path, path+".bad"); rerr != nil {
		log.Printf("openace: setting app.json aside failed: %v", rerr)
	} else {
		log.Printf("openace: old app.json saved as %s.bad", path)
	}
	return AppConfig{}
}

// serve starts a server on preferred (or a free port) and saves the port
// when it differs from app.json's.
func (c *Controller) serve(ctx context.Context, preferred int) (Runner, int, error) {
	ln, port, err := ChooseListener(preferred)
	if err != nil {
		return nil, 0, err
	}
	r, err := c.Start(ctx, ln)
	if err != nil {
		ln.Close()
		return nil, 0, err
	}
	if cfg, err := LoadConfig(c.ConfigPath); err != nil {
		log.Printf("openace: cannot read app.json: %v", err)
	} else if cfg.Port != port {
		cfg.Port = port
		if err := SaveConfig(c.ConfigPath, cfg); err != nil {
			log.Printf("openace: saving the port failed: %v", err)
		}
	}
	return r, port, nil
}

// URL is the running server's address; "" when none runs.
func (c *Controller) URL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run == nil {
		return ""
	}
	return c.run.URL()
}

// Port is the loopback port the app serves on.
func (c *Controller) Port() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.port
}

// Busy is the running server's Busy; 0 when none runs.
func (c *Controller) Busy() int {
	c.mu.Lock()
	r := c.run
	c.mu.Unlock()
	if r == nil {
		return 0
	}
	return r.Busy()
}

// Stop stops the server, after a home switch in progress, and keeps a
// pending one from starting another.
func (c *Controller) Stop() error {
	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	c.mu.Lock()
	r := c.run
	if c.stopCh != nil && !c.stopped {
		close(c.stopCh)
	}
	c.run, c.stopped = nil, true
	c.mu.Unlock()
	if r == nil {
		return nil
	}
	return r.Stop()
}

// UseHome saves dir as the home in app.json and returns; a moment later the
// server is stopped and started again on dir, on the same port, and the
// window reloaded. The restart waits because the caller is a request to the
// very server it stops. If the new home does not start, the old one is
// saved and started again and OnRestartError gets the error. UseHome
// refuses with ErrBusy while work runs.
func (c *Controller) UseHome(dir string) error {
	// The lock is held only to claim the switch: Busy reads the database
	// and SaveConfig syncs to disk, and Busy() (the quit check on the main
	// thread) must not wait for them.
	c.mu.Lock()
	switch {
	case c.run == nil:
		c.mu.Unlock()
		return errNotRunning
	case c.switching:
		c.mu.Unlock()
		return errSwitching
	}
	r, stopCh := c.run, c.stopCh
	c.switching = true
	c.mu.Unlock()
	started := false
	defer func() {
		if !started {
			c.mu.Lock()
			c.switching = false
			c.mu.Unlock()
		}
	}()

	if r.Busy() > 0 {
		return ErrBusy
	}
	cfg, err := LoadConfig(c.ConfigPath)
	if err != nil {
		return err
	}
	old := cfg.Home
	cfg.Home = dir
	if err := SaveConfig(c.ConfigPath, cfg); err != nil {
		return err
	}
	delay := c.RestartDelay
	if delay <= 0 {
		delay = defaultRestartDelay
	}
	started = true
	c.pending.Add(1)
	go func() {
		defer c.pending.Done()
		t := time.NewTimer(delay)
		defer t.Stop()
		select {
		case <-t.C:
		case <-stopCh:
			// The app is quitting: no restart, app.json keeps dir for
			// the next launch.
			c.mu.Lock()
			c.switching = false
			c.mu.Unlock()
			return
		}
		if err := c.switchHome(old, dir); err != nil {
			if c.OnRestartError != nil {
				c.OnRestartError(err)
			} else {
				log.Printf("openace: switch data folder: %v", err)
			}
		}
	}()
	return nil
}

// switchHome replaces the running server with one on dir, going back to
// old when that fails.
func (c *Controller) switchHome(old, dir string) error {
	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	defer func() {
		c.mu.Lock()
		c.switching = false
		c.mu.Unlock()
	}()
	c.mu.Lock()
	if c.stopped || c.run == nil {
		c.mu.Unlock()
		return nil // the app is quitting; app.json already names dir
	}
	r, port, ctx := c.run, c.port, c.ctx
	c.run = nil
	c.mu.Unlock()

	if err := r.Stop(); err != nil {
		log.Printf("openace: the old server stopped with an error: %v", err)
	}
	prev, hadPrev := os.LookupEnv("OPENACE_HOME")
	err := os.Setenv("OPENACE_HOME", dir)
	var nr Runner
	if err == nil {
		nr, port, err = c.serve(ctx, port)
	}
	if err == nil {
		c.started(nr, port)
		return nil
	}

	// Back to the old home: app.json, OPENACE_HOME, then its server.
	if cfg, lerr := LoadConfig(c.ConfigPath); lerr == nil {
		cfg.Home = old
		if serr := SaveConfig(c.ConfigPath, cfg); serr != nil {
			log.Printf("openace: restoring app.json failed: %v", serr)
		}
	} else {
		log.Printf("openace: cannot read app.json: %v", lerr)
	}
	if hadPrev {
		os.Setenv("OPENACE_HOME", prev)
	} else {
		os.Unsetenv("OPENACE_HOME")
	}
	or, oport, oerr := c.serve(ctx, port)
	if oerr != nil {
		return errors.Join(err, fmt.Errorf("restarting the old data folder failed: %w", oerr))
	}
	c.started(or, oport)
	return err
}

// started makes r the running server and shows it in the window.
func (c *Controller) started(r Runner, port int) {
	c.mu.Lock()
	c.run, c.port = r, port
	c.mu.Unlock()
	if c.Reload != nil {
		c.Reload(r.URL())
	}
}

// wait returns once no home switch is pending.
func (c *Controller) wait() { c.pending.Wait() }

// PickFolder asks the owner for a folder with the native dialog; "" when
// cancelled. The dialog cannot be cancelled through ctx.
func (c *Controller) PickFolder(ctx context.Context) (string, error) {
	if c.Pick == nil {
		return "", errors.New("the folder picker is not available")
	}
	return c.Pick()
}

// Switching reports whether a home switch UseHome accepted is still
// pending (waiting, or replacing the server).
func (c *Controller) Switching() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.switching
}

// RefreshPath reads the login shell's PATH again into this process, which
// the agents' sessions inherit.
func (c *Controller) RefreshPath() {
	loginpath.Apply(log.Printf)
}
