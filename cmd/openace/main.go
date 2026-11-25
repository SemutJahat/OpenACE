// Command openace orchestrates CLI AI agents.
package main

import (
	"os"

	"openace/internal/app"
)

func main() { os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr)) }
