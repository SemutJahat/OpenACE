// Command openace orchestrates CLI AI agents.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"openace/internal/home"
	"openace/internal/hookcli"
	"openace/internal/server"
	"openace/internal/session"
	"openace/internal/store"
	"openace/web"
)

// addr is where `openace serve` listens: this machine only.
const addr = "127.0.0.1:7878"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch args[0] {
	case "version":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		fmt.Fprintln(stdout, "openace dev")
		return 0
	case "serve":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if err := serve(stderr); err != nil {
			fmt.Fprintf(stderr, "openace serve: %v\n", err)
			return 1
		}
		return 0
	case "hook":
		// Agents' hooks run this: it takes its own flags, ignores others
		// and always succeeds.
		return hookcli.Run(args[1:], os.Getenv, os.Stdin, stdout)
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: openace <serve|hook|version> [flags]")
}

// serve runs the server until SIGINT or SIGTERM, then ends every session.
func serve(stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(home.Dir(), 0o700); err != nil {
		return err
	}
	sock := home.SocketPath()
	if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		c.Close()
		return fmt.Errorf("server lain sudah berjalan (%s)", sock)
	}
	st, err := store.Open(home.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := st.MarkOrphansExited(ctx); err != nil {
		return err
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}

	var srv *server.Server
	mgr := session.NewManager(func(s *session.Session) { srv.SessionChanged(s) })
	mgr.Socket = sock
	srv = server.New(server.Config{Store: st, Sessions: mgr, Bin: bin, Web: web.Dist})

	// A socket left by a server that did not shut down cleanly.
	_ = os.Remove(sock)
	hookLn, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	defer os.Remove(sock)
	defer hookLn.Close()
	if err := os.Chmod(sock, 0o600); err != nil {
		return err
	}
	go func() {
		if err := srv.ServeHooks(hookLn); err != nil {
			fmt.Fprintf(stderr, "openace: socket hook: %v\n", err)
		}
	}()

	httpLn, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- httpSrv.Serve(httpLn) }()
	fmt.Fprintf(stderr, "openace: http://%s\n", addr)

	select {
	case <-ctx.Done():
		err = nil
	case err = <-served:
	}
	stop()
	mgr.CloseAll()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
