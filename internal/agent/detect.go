package agent

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"openace/internal/proc"
)

// Detect finds the preset's command on PATH and asks it for its version.
func Detect(p Preset) (path, version string, err error) {
	path, err = exec.LookPath(p.Command)
	if err != nil {
		return "", "", fmt.Errorf("%s tidak ditemukan di PATH", p.Command)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	proc.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return path, "", fmt.Errorf("%s --version: %w", p.Command, err)
	}
	return path, strings.TrimSpace(string(out)), nil
}
