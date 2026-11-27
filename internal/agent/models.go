package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"openace/internal/proc"
)

// Model is one selectable model of an agent.
type Model struct{ ID, Label string }

// modelListTimeout bounds the CLI's model list command.
var modelListTimeout = 30 * time.Second

// ParseModels reads one model per line: id, optionally a tab and a label.
// Blank lines, ids with whitespace and repeated ids are skipped.
func ParseModels(out string) []Model {
	var models []Model
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		id, label, _ := strings.Cut(line, "\t")
		id, label = strings.TrimSpace(id), strings.TrimSpace(label)
		if id == "" || strings.ContainsAny(id, " \t\r") || seen[id] {
			continue
		}
		seen[id] = true
		if label == "" {
			label = id
		}
		models = append(models, Model{ID: id, Label: label})
	}
	return models
}

// ListModels returns the models of a preset. source is "cli" when the
// agent's own command is used, "preset" for a fixed list, else "none".
func ListModels(ctx context.Context, p Preset) (models []Model, source string, err error) {
	if len(p.ModelList) == 0 {
		if len(p.ModelHints) == 0 {
			return nil, "none", nil
		}
		for _, id := range p.ModelHints {
			models = append(models, Model{ID: id, Label: id})
		}
		return models, "preset", nil
	}
	path, lerr := exec.LookPath(p.ModelList[0])
	if lerr != nil {
		return nil, "cli", fmt.Errorf("%s not found in PATH", p.ModelList[0])
	}
	cctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, path, p.ModelList[1:]...)
	proc.HideWindow(cmd)
	cmd.WaitDelay = time.Second
	out, rerr := cmd.Output()
	if rerr != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return nil, "cli", fmt.Errorf("the model list did not appear within %d seconds", int(modelListTimeout/time.Second))
		}
		var exitErr *exec.ExitError
		if errors.As(rerr, &exitErr) {
			for _, line := range strings.Split(string(exitErr.Stderr), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					if r := []rune(line); len(r) > 200 {
						line = string(r[:200])
					}
					return nil, "cli", fmt.Errorf("could not fetch the model list: %w: %s", rerr, line)
				}
			}
		}
		return nil, "cli", fmt.Errorf("could not fetch the model list: %w", rerr)
	}
	return ParseModels(string(out)), "cli", nil
}
