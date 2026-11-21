package image

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// CLI makes images by running an installed, logged-in CLI from a command
// template, never through a shell. Placeholders {prompt} {size} {out} {dir}
// are replaced inside tokens, each value staying inside its one argument; a
// token that is exactly {refs_flags} becomes "-i <ref>" per reference.
type CLI struct {
	Command string
}

// placeholders are the values a template may use.
var placeholders = []string{"{prompt}", "{size}", "{out}", "{dir}", "{refs_flags}"}

// Tokenize splits a command template like a simple shell: whitespace
// separates words; single quotes keep everything literally; double quotes
// keep whitespace; a backslash outside single quotes takes the next
// character literally.
func Tokenize(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\'':
			inWord = true
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur.WriteRune(rs[j])
				j++
			}
			if j == len(rs) {
				return nil, errors.New("tanda kutip tunggal tidak ditutup")
			}
			i = j
		case c == '"':
			inWord = true
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				if rs[j] == '\\' {
					j++
					if j == len(rs) {
						break
					}
				}
				cur.WriteRune(rs[j])
			}
			if j >= len(rs) {
				return nil, errors.New("tanda kutip ganda tidak ditutup")
			}
			i = j
		case c == '\\':
			if i+1 == len(rs) {
				return nil, errors.New("garis miring terbalik di akhir perintah")
			}
			inWord = true
			i++
			cur.WriteRune(rs[i])
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			inWord = true
			cur.WriteRune(c)
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}

// CheckTemplate reports whether tpl can be run: it splits, has a program,
// and the program is not a placeholder.
func CheckTemplate(tpl string) error {
	toks, err := Tokenize(tpl)
	if err != nil {
		return err
	}
	if len(toks) == 0 {
		return errors.New("perintah kosong")
	}
	for _, p := range placeholders {
		if strings.Contains(toks[0], p) {
			return errors.New("program tidak boleh berupa placeholder")
		}
	}
	return nil
}

// Expand turns tpl into the argv for req.
func Expand(tpl string, req Request) ([]string, error) {
	if err := CheckTemplate(tpl); err != nil {
		return nil, err
	}
	toks, _ := Tokenize(tpl)
	// One pass: a value that looks like a placeholder is not expanded again.
	r := strings.NewReplacer("{prompt}", req.Prompt, "{size}", req.Size, "{out}", req.Out, "{dir}", req.Dir)
	argv := make([]string, 0, len(toks)+2*len(req.Refs))
	for _, t := range toks {
		if t == "{refs_flags}" {
			for _, ref := range req.Refs {
				argv = append(argv, "-i", ref)
			}
			continue
		}
		argv = append(argv, r.Replace(t))
	}
	return argv, nil
}

// cleanEnv is env without OpenACE's own variables (session tokens).
func cleanEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "OPENACE_") {
			out = append(out, kv)
		}
	}
	return out
}

// tail keeps the last bytes written to it.
type tail struct{ b []byte }

const tailMax = 4096

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > tailMax {
		t.b = t.b[len(t.b)-tailMax:]
	}
	return len(p), nil
}

func (c CLI) Generate(ctx context.Context, req Request) (Result, error) {
	argv, err := Expand(c.Command, req)
	if err != nil {
		return Result{}, ProviderError{"template perintah mesin gambar tidak valid: " + err.Error()}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = req.Dir
	cmd.Env = cleanEnv(os.Environ())
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	// Its own process group, so a timeout kills the CLI's children too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return Result{}, ProviderError{"perintah mesin gambar tidak ditemukan: " + argv[0]}
		}
		msg := fmt.Sprintf("mesin gambar gagal (%v)", err)
		if t := truncate(lastLines(string(out.b)), 200); t != "" {
			msg += ": " + t
		}
		return Result{}, ProviderError{msg}
	}
	if err := CheckFile(req.Out); err != nil {
		return Result{}, err
	}
	return Result{Model: req.Model}, nil
}

// lastLines is the end of a CLI's output, where its error usually is.
func lastLines(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return strings.Join(lines, " ")
}
