// Package agentcli is the agent-facing side of OpenACE: `openace report`,
// `ask`, `artifact` and `task show`. Each posts to the server's Unix socket
// (the one hooks use) at /agent/<action> and, unlike hooks, reports failures.
package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	notTaskSession = "openace: bukan sesi tugas OpenACE (OPENACE_TASK kosong)"
	askSent        = "pertanyaan terkirim; jawabannya akan diketik ke sesi ini"
	callWait       = 30 * time.Second
	maxResponse    = 1 << 20
)

var outcomes = map[string]bool{"done": true, "partly": true, "nothing": true, "blocked": true, "refused": true, "failed": true}

// Run executes agent command cmd with args. It returns 0 on success, 1 when
// the call was refused or failed (message on stderr) and 2 on misuse.
func Run(cmd string, args []string, env func(string) string, stdout, stderr io.Writer) int {
	req, ok := parse(cmd, args, stderr)
	if !ok {
		return 2
	}
	session, token, sock, task := env("OPENACE_SESSION"), env("OPENACE_TOKEN"), env("OPENACE_SOCKET"), env("OPENACE_TASK")
	if session == "" || token == "" || sock == "" || task == "" {
		fmt.Fprintln(stderr, notTaskSession)
		return 1
	}
	req.body["session"], req.body["token"], req.body["task"] = session, token, task

	data, err := call(sock, req.action, req.body)
	if err != nil {
		fmt.Fprintf(stderr, "openace: %v\n", err)
		return 1
	}
	if err := req.print(data, stdout); err != nil {
		fmt.Fprintf(stderr, "openace: respons server tidak terbaca: %v\n", err)
		return 1
	}
	return 0
}

type request struct {
	action string
	body   map[string]any
	print  func(data []byte, out io.Writer) error
}

func noOutput([]byte, io.Writer) error { return nil }

func usage(stderr io.Writer, format string, a ...any) {
	fmt.Fprintf(stderr, "openace: "+format+"\n", a...)
}

// flagSet parses flags that may come before or after the positional
// arguments, returning the positionals.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	return pos, nil
}

func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func parse(cmd string, args []string, stderr io.Writer) (request, bool) {
	switch cmd {
	case "report":
		fs := newFlags("report", stderr)
		outcome := fs.String("outcome", "", "done|partly|nothing|blocked|refused|failed")
		note := fs.String("note", "", "catatan singkat")
		pos, err := parseFlags(fs, args)
		if err != nil {
			return request{}, false
		}
		if len(pos) > 0 {
			usage(stderr, "report: argumen tak dikenal %q", pos[0])
			return request{}, false
		}
		if !outcomes[*outcome] {
			usage(stderr, "report: --outcome wajib, salah satu dari done, partly, nothing, blocked, refused, failed")
			return request{}, false
		}
		return request{"report", map[string]any{"outcome": *outcome, "note": *note}, noOutput}, true

	case "ask":
		q := strings.TrimSpace(strings.Join(args, " "))
		if q == "" {
			usage(stderr, "pemakaian: openace ask <pertanyaan>")
			return request{}, false
		}
		return request{"ask", map[string]any{"question": q}, func(_ []byte, out io.Writer) error {
			_, err := fmt.Fprintln(out, askSent)
			return err
		}}, true

	case "artifact":
		return parseArtifact(args, stderr)

	case "task":
		if len(args) != 1 || args[0] != "show" {
			usage(stderr, "pemakaian: openace task show")
			return request{}, false
		}
		return request{"task", map[string]any{}, func(data []byte, out io.Writer) error {
			var r struct {
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			_, err := io.WriteString(out, r.Prompt)
			return err
		}}, true
	}
	usage(stderr, "perintah agent tak dikenal %q", cmd)
	return request{}, false
}

func parseArtifact(args []string, stderr io.Writer) (request, bool) {
	if len(args) == 0 {
		usage(stderr, "pemakaian: openace artifact <put|list|get> ...")
		return request{}, false
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "put":
		fs := newFlags("artifact put", stderr)
		kind := fs.String("kind", "", "jenis artefak")
		pos, err := parseFlags(fs, rest)
		if err != nil {
			return request{}, false
		}
		if len(pos) != 1 {
			usage(stderr, "pemakaian: openace artifact put <path> [--kind <k>]")
			return request{}, false
		}
		path := pos[0]
		return request{"artifact-put", map[string]any{"path": path, "kind": *kind}, func(data []byte, out io.Writer) error {
			var r struct {
				Version int `json:"version"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			_, err := fmt.Fprintf(out, "%s v%d\n", path, r.Version)
			return err
		}}, true
	case "list":
		if len(rest) != 0 {
			usage(stderr, "pemakaian: openace artifact list")
			return request{}, false
		}
		return request{"artifact-list", map[string]any{}, func(data []byte, out io.Writer) error {
			var items []struct {
				Path    string `json:"path"`
				Kind    string `json:"kind"`
				Version int    `json:"version"`
			}
			if err := json.Unmarshal(data, &items); err != nil {
				return err
			}
			for _, it := range items {
				line := fmt.Sprintf("%s v%d", it.Path, it.Version)
				if it.Kind != "" {
					line += " (" + it.Kind + ")"
				}
				fmt.Fprintln(out, line)
			}
			return nil
		}}, true
	case "get":
		if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
			usage(stderr, "pemakaian: openace artifact get <path>")
			return request{}, false
		}
		return request{"artifact-get", map[string]any{"path": rest[0]}, func(data []byte, out io.Writer) error {
			var r struct {
				Abs string `json:"abs"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			_, err := fmt.Fprintln(out, r.Abs)
			return err
		}}, true
	}
	usage(stderr, "artifact: subperintah tak dikenal %q (put, list, get)", sub)
	return request{}, false
}

// call posts body to /agent/<action> on the Unix socket and returns the
// response body, or the server's error message for a non-2xx status.
func call(sock, action string, body map[string]any) ([]byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
		DisableKeepAlives: true,
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://openace/agent/"+action, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("server OpenACE tidak terjangkau: %v", err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if res.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(out, &e) == nil && e.Error != "" {
			return nil, fmt.Errorf("%s", e.Error)
		}
		return nil, fmt.Errorf("ditolak server (status %d)", res.StatusCode)
	}
	return out, nil
}
