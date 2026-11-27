// Command openace-app is the OpenACE desktop app: the server runs in this
// process, its UI in a native window, with a menu bar icon. Given any
// argument, or run through the `openace` command link, it behaves as the
// openace binary instead, so agents' hooks (OPENACE_BIN) and `openace`
// commands work, and a wrong command fails with usage like the CLI does.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"openace/internal/app"
	"openace/internal/desktop"
	"openace/internal/loginpath"
)

//go:embed resources/tray.png
var trayIcon []byte

// busyRefresh is how often the menu bar's task count is updated.
const busyRefresh = 5 * time.Second

func main() {
	if desktop.WantsCLI(os.Args) {
		os.Exit(app.Run(desktop.CLIArgs(os.Args), os.Stdout, os.Stderr))
	}
	mygo.App.SetName("OpenACE")
	configPath, err := configPath()
	if err != nil {
		log.Fatalf("openace: %v", err)
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	loginpath.Apply(log.Printf)

	var win atomic.Pointer[mygo.Window]
	showWindow := func() {
		if w := win.Load(); w != nil {
			w.Show()
			w.Focus()
			mygo.App.Focus()
		}
	}

	c := &desktop.Controller{ConfigPath: configPath}
	c.Start = func(ctx context.Context, ln net.Listener) (desktop.Runner, error) {
		return app.Start(ctx, app.Options{Listener: ln, Stderr: os.Stderr, Desktop: c})
	}
	c.Pick = func() (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Directory: true, CreateDirectories: true})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	c.Reload = func(url string) {
		if w := win.Load(); w != nil {
			if err := w.Page().LoadURL(url); err != nil {
				log.Printf("openace: reload window: %v", err)
			}
		}
	}
	c.OnRestartError = func(err error) {
		mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError,
			Message: "Could not switch the data folder.", Detail: err.Error()})
	}

	// quitting is set once a quit is going ahead, so closing the window then
	// really closes it. guard asks before a quit stops running tasks, but
	// never during a logout, restart or shutdown, which a cancelled quit
	// would cancel.
	var quitting atomic.Bool
	var guard desktop.QuitGuard
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		ending := sessionEnding()
		n := 0
		if !ending {
			n = c.Busy()
		}
		switch guard.Decide(n, ending) {
		case desktop.QuitNow:
			quitting.Store(true)
			return
		case desktop.QuitWait:
			e.PreventDefault() // the dialog is already open
			return
		}
		e.PreventDefault()
		go func() {
			res, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning,
				Message: quitMessage(n),
				Buttons: []string{"Quit", "Cancel"}, DefaultButton: 1, CancelButton: 1})
			yes := err == nil && res.Button == 0
			guard.Answered(yes)
			if yes {
				mygo.App.Quit()
			}
		}()
	})
	// The app lives on in the menu bar when its window is closed.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(bool) { showWindow() })
	mygo.App.OnSecondInstance(func([]string, string) { showWindow() })

	mygo.App.WhenReady(func() {
		if err := watchSessionEnd(); err != nil {
			log.Printf("openace: watch logout: %v", err)
		}
		// Starting the server and its dialogs block: off the main thread.
		go func() {
			if !launch(c) {
				mygo.App.Quit()
				return
			}
			w := newWindow(c, &quitting)
			win.Store(w)
			if err := newTray(c, showWindow); err != nil {
				log.Printf("openace: menu bar icon: %v", err)
			}
		}()
	})
	// The server stops once, from OnQuit or after Run. On Windows a logout
	// fires OnQuit (without OnBeforeQuit) and the process may be killed right
	// after, so stopping here is what makes it clean.
	stop := sync.OnceFunc(func() {
		if err := c.Stop(); err != nil {
			log.Printf("openace: the server stopped with an error: %v", err)
		}
	})
	mygo.App.OnQuit(stop)
	if err := mygo.App.Run(); err != nil {
		log.Printf("openace: %v", err)
	}
	stop()
}

// configPath is $OPENACE_APP_CONFIG (tests and development), else app.json
// in the app's user data folder. With OPENACE_APP_CONFIG the app's other
// files (window state) go next to it too, so a test run leaves the owner's
// own app data alone.
func configPath() (string, error) {
	if p := os.Getenv("OPENACE_APP_CONFIG"); p != "" {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		mygo.App.SetPath(mygo.PathUserData, filepath.Dir(abs))
		return abs, nil
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "app.json"), nil
}

// launch starts the server, offering to try again while another server
// holds the home. It reports whether the server runs.
func launch(c *desktop.Controller) bool {
	for {
		_, err := c.Launch(context.Background())
		if err == nil {
			return true
		}
		if errors.Is(err, app.ErrHomeBusy) {
			res, derr := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning,
				Message: "OpenACE is already running for this data folder (for example `openace serve` in a terminal). Stop it first, then try again.",
				Buttons: []string{"Try again", "Quit"}, CancelButton: 1})
			if derr == nil && res.Button == 0 {
				continue
			}
			return false
		}
		mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError,
			Message: "OpenACE failed to start.", Detail: err.Error()})
		return false
	}
}

// newWindow opens the main window on the server's UI. Closing it hides it,
// unless the app is quitting. Only the app's own pages load in it: other
// links open in the default browser.
func newWindow(c *desktop.Controller, quitting *atomic.Bool) *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{Title: "OpenACE", URL: c.URL(), Width: 1280, Height: 800,
		MinWidth: 960, MinHeight: 600, StateKey: "main"})
	w.OnClose(func(e *mygo.CloseEvent) {
		if !quitting.Load() {
			e.PreventDefault()
			w.Hide()
		}
	})
	w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		if desktop.IsAppURL(e.URL, c.Port()) {
			return
		}
		e.PreventDefault()
		openExternal(e.URL)
	})
	// target=_blank links and window.open() never open app windows.
	w.Page().SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		openExternal(req.URL)
		return nil
	})
	return w
}

// openExternal opens url in the default browser (or mail app) when it is
// one that may leave the app.
func openExternal(url string) {
	if !desktop.IsExternalURL(url) {
		return
	}
	go func() {
		if err := mygo.Shell.OpenExternal(url); err != nil {
			log.Printf("openace: open %s: %v", url, err)
		}
	}()
}

// newTray adds the menu bar icon, whose menu shows the window, the number
// of running tasks and Quit.
func newTray(c *desktop.Controller, showWindow func()) error {
	busyLabel := func() string { return busyText(c.Busy()) }
	busy := &mygo.MenuItem{Label: busyLabel(), Disabled: true}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Open OpenACE", Click: func(*mygo.MenuItem, *mygo.Window) { showWindow() }},
		busy,
		mygo.Separator(),
		{Label: "Quit", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	if _, err := mygo.NewTray(mygo.TrayOptions{ID: "main", Icon: trayIcon, IconIsTemplate: true,
		ToolTip: "OpenACE", Menu: menu}); err != nil {
		return err
	}
	go func() {
		for range time.Tick(busyRefresh) {
			busy.SetLabel(busyLabel())
		}
	}()
	return nil
}

// quitMessage is the quit dialog text for n running tasks.
func quitMessage(n int) string {
	if n == 1 {
		return "1 task is running. Quitting will stop it; it resumes when OpenACE opens again."
	}
	return fmt.Sprintf("%d tasks are running. Quitting will stop them all; they resume when OpenACE opens again.", n)
}

// busyText is the tray label for n running tasks.
func busyText(n int) string {
	switch n {
	case 0:
		return "No tasks running"
	case 1:
		return "1 task running"
	}
	return fmt.Sprintf("%d tasks running", n)
}
