package agent

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fakeAgy(t *testing.T, body string) {
	t.Helper()
	needsSh(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/bin:/usr/bin")
}

func TestParseModels(t *testing.T) {
	in := "Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\n\nclaude-opus-5-5-low\tClaude Opus 5.5 (Low)\nbare-id\ngemini-4-neon-high\tdup\n"
	want := []Model{
		{"gemini-4-neon-high", "Gemini 4 Neon (High)"},
		{"claude-opus-5-5-low", "Claude Opus 5.5 (Low)"},
		{"bare-id", "bare-id"},
	}
	if got := ParseModels(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestListModelsCLI(t *testing.T) {
	fakeAgy(t, `printf 'gemini-4-neon-high\tGemini 4 Neon (High)\n'; printf 'warn: x\ty\n' >&2`)
	p, _ := Find("antigravity")
	ms, src, err := ListModels(context.Background(), p)
	if err != nil || src != "cli" || len(ms) != 1 || ms[0].ID != "gemini-4-neon-high" {
		t.Fatalf("ms=%v src=%s err=%v", ms, src, err)
	}
}

func TestListModelsCLIFails(t *testing.T) {
	fakeAgy(t, "echo boom >&2\nexit 3")
	p, _ := Find("antigravity")
	ms, src, err := ListModels(context.Background(), p)
	if err == nil || !strings.Contains(err.Error(), "daftar model") || !strings.Contains(err.Error(), "boom") || src != "cli" || len(ms) != 0 {
		t.Fatalf("ms=%v src=%s err=%v", ms, src, err)
	}
}

func TestListModelsTimeout(t *testing.T) {
	old := modelListTimeout
	modelListTimeout = 100 * time.Millisecond
	t.Cleanup(func() { modelListTimeout = old })
	fakeAgy(t, "sleep 5")
	p, _ := Find("antigravity")
	start := time.Now()
	ms, src, err := ListModels(context.Background(), p)
	if err == nil || !strings.Contains(err.Error(), "tidak keluar dalam") || len(ms) != 0 || src != "cli" || time.Since(start) > 2*time.Second {
		t.Fatalf("ms=%v src=%s err=%v after %v", ms, src, err, time.Since(start))
	}
}

func TestListModelsMissing(t *testing.T) {
	t.Setenv("PATH", "")
	p, _ := Find("antigravity")
	_, _, err := ListModels(context.Background(), p)
	if err == nil || !strings.Contains(err.Error(), "agy tidak ditemukan di PATH") {
		t.Fatalf("err=%v", err)
	}
}

func TestListModelsHintsAndNone(t *testing.T) {
	p, _ := Find("claude")
	ms, src, err := ListModels(context.Background(), p)
	var ids []string
	for _, m := range ms {
		if m.Label != m.ID {
			t.Fatalf("label %v", m)
		}
		ids = append(ids, m.ID)
	}
	if err != nil || src != "preset" || !reflect.DeepEqual(ids, []string{"fable", "opus", "sonnet", "haiku"}) {
		t.Fatalf("ids=%v src=%s err=%v", ids, src, err)
	}
	p, _ = Find("codex")
	ms, src, err = ListModels(context.Background(), p)
	if err != nil || src != "none" || len(ms) != 0 {
		t.Fatalf("ms=%v src=%s err=%v", ms, src, err)
	}
}
