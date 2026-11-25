// Package app holds what the openace binary does: the command dispatcher and
// the server it runs.
package app

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"openace/internal/agentcli"
	"openace/internal/hookcli"
)

// defaultAddr is where `openace serve` listens unless --addr says otherwise.
const defaultAddr = "127.0.0.1:7878"

// agentCommands are the commands agents run; unlike hooks they report failures.
var agentCommands = map[string]bool{
	"report": true, "ask": true, "artifact": true, "task": true, "skill": true, "tts": true, "image": true,
	"asset": true, "render": true, "fetch": true, "transcribe": true, "export": true, "frames": true,
	"copywriting": true, "visual": true, "plan": true, "say": true, "director": true,
}

// IsCommand reports whether name is a command Run knows.
func IsCommand(name string) bool {
	switch name {
	case "version", "serve", "hook":
		return true
	}
	return agentCommands[name]
}

// Run executes one openace command and returns its exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch {
	case args[0] == "version":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		fmt.Fprintln(stdout, "openace dev")
		return 0
	case args[0] == "serve":
		addr := fs.String("addr", defaultAddr, "alamat listen (hanya loopback)")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if err := checkLoopbackAddr(*addr); err != nil {
			fmt.Fprintf(stderr, "openace serve: %v\n", err)
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := Serve(ctx, *addr, stderr); err != nil {
			fmt.Fprintf(stderr, "openace serve: %v\n", err)
			return 1
		}
		return 0
	case args[0] == "hook":
		// Agents' hooks run this: it takes its own flags, ignores others
		// and always succeeds.
		return hookcli.Run(args[1:], os.Getenv, os.Stdin, stdout)
	case agentCommands[args[0]]:
		// Agent commands: unlike hooks they report failures.
		return agentcli.Run(args[0], args[1:], os.Getenv, stdout, stderr)
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: openace <serve|hook|version|report|ask|artifact|task|skill|tts|image|asset|render|fetch|transcribe|export|frames|copywriting|visual|plan|say|director> [flags]")
}

// checkLoopbackAddr accepts only host:port with host 127.0.0.1, ::1 or
// localhost: the server drives local shells and must not face the network.
func checkLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("--addr %q tidak valid, pakai bentuk host:port (contoh 127.0.0.1:7878)", addr)
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return nil
	}
	return fmt.Errorf("--addr %q ditolak: hanya alamat loopback (127.0.0.1, ::1, localhost) yang diizinkan", addr)
}
