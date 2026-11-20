// Command openace orchestrates CLI AI agents.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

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
	case "serve", "hook":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		fmt.Fprintf(stderr, "openace %s: belum tersedia\n", args[0])
		return 1
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: openace <serve|hook|version> [flags]")
}
