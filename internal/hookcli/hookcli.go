// Package hookcli is `openace hook`: the command an agent's hooks run to
// tell the OpenACE server what the agent is doing.
package hookcli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	maxPayload = 1 << 20 // bytes of stdin forwarded
	// stdinWait bounds waiting for stdin: an agent that leaves it open
	// without writing must not hold the hook up.
	stdinWait = time.Second
	postWait  = 3 * time.Second
)

// Run reports the hook named by args (--event X [--state Y] [--reply Z]) for
// the session in OPENACE_SESSION/OPENACE_TOKEN to the server on
// OPENACE_SOCKET, with stdin as its payload. It always returns 0 so a hook
// never breaks the agent, ignores flags it does not know, and writes to
// stdout only the --reply value, whether or not the report got through.
func Run(args []string, env func(string) string, stdin io.Reader, stdout io.Writer) int {
	f := parse(args)
	id, token, sock := env("OPENACE_SESSION"), env("OPENACE_TOKEN"), env("OPENACE_SOCKET")
	if id != "" && token != "" && sock != "" {
		post(sock, body{
			Session: id,
			Token:   token,
			Event:   f.event,
			State:   f.state,
			Payload: payload(readStdin(stdin)),
		})
	}
	if f.reply != "" {
		_, _ = io.WriteString(stdout, f.reply)
	}
	return 0
}

type flags struct{ event, state, reply string }

// parse reads --name value and --name=value (one dash works too), skipping
// anything else.
func parse(args []string) flags {
	var f flags
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name := strings.TrimLeft(a, "-")
		value, hasValue := "", false
		if k, v, ok := strings.Cut(name, "="); ok {
			name, value, hasValue = k, v, true
		}
		var dst *string
		switch name {
		case "event":
			dst = &f.event
		case "state":
			dst = &f.state
		case "reply":
			dst = &f.reply
		default:
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				break
			}
			i++
			value = args[i]
		}
		*dst = value
	}
	return f
}

type body struct {
	Session string          `json:"session"`
	Token   string          `json:"token"`
	Event   string          `json:"event"`
	State   string          `json:"state"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// readStdin returns up to maxPayload bytes of r, or nil when r is a
// terminal (reading it would take the user's keys) or stays silent past
// stdinWait.
func readStdin(r io.Reader) []byte {
	if r == nil {
		return nil
	}
	if f, ok := r.(*os.File); ok {
		fi, err := f.Stat()
		if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return nil
		}
	}
	got := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(io.LimitReader(r, maxPayload))
		got <- b
	}()
	select {
	case b := <-got:
		return b
	case <-time.After(stdinWait):
		return nil
	}
}

// payload is b as JSON: itself when it is JSON, otherwise a string.
func payload(b []byte) json.RawMessage {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil
	}
	if json.Valid(b) {
		return b
	}
	s, _ := json.Marshal(string(b))
	return s
}

func post(sock string, b body) {
	data, err := json.Marshal(b)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), postWait)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://openace/hook", bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	res.Body.Close()
}
