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
	"math"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	notTaskSession     = "openace: bukan sesi tugas OpenACE (OPENACE_TASK kosong)"
	notDirectorSession = "openace: bukan sesi Director OpenACE (OPENACE_SESSION/OPENACE_TOKEN/OPENACE_SOCKET kosong)"
	notDirector        = "openace: perintah ini hanya untuk Director"
	askSent            = "pertanyaan terkirim; jawabannya akan diketik ke sesi ini"
	callWait           = 30 * time.Second
	toolWait           = 11 * time.Minute
	renderWait         = 16 * time.Minute
	maxResponse        = 1 << 20
)

var outcomes = map[string]bool{"done": true, "partly": true, "nothing": true, "blocked": true, "refused": true, "failed": true}

// Run executes agent command cmd with args. It returns 0 on success, 1 when
// the call was refused or failed (message on stderr) and 2 on misuse.
func Run(cmd string, args []string, env func(string) string, stdout, stderr io.Writer) int {
	req, ok := parse(cmd, args, stderr)
	if !ok {
		return 2
	}
	session, token, sock := env("OPENACE_SESSION"), env("OPENACE_TOKEN"), env("OPENACE_SOCKET")
	if cmd == "say" || cmd == "director" {
		prod := env("OPENACE_DIRECTOR")
		if prod == "" {
			fmt.Fprintln(stderr, notDirector)
			return 2
		}
		if session == "" || token == "" || sock == "" {
			fmt.Fprintln(stderr, notDirectorSession)
			return 1
		}
		req.body["session"], req.body["token"], req.body["production"] = session, token, prod
	} else {
		task := env("OPENACE_TASK")
		if session == "" || token == "" || sock == "" || task == "" {
			fmt.Fprintln(stderr, notTaskSession)
			return 1
		}
		req.body["session"], req.body["token"], req.body["task"] = session, token, task
	}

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

	case "skill":
		return parseSkill(args, stderr)
	case "tts":
		return parseTTS(args, stderr)
	case "image":
		return parseImage(args, stderr)
	case "asset":
		return parseAsset(args, stderr)
	case "render":
		return parseRender(args, stderr)
	case "fetch":
		return parseFetch(args, stderr)
	case "transcribe":
		return parseTranscribe(args, stderr)
	case "export":
		return parseExport(args, stderr)
	case "frames":
		return parseFrames(args, stderr)
	case "copywriting", "visual":
		return parseMaster(cmd, args, stderr)
	case "plan":
		return parsePlan(args, stderr)

	case "say":
		text := strings.TrimSpace(strings.Join(args, " "))
		if text == "" {
			usage(stderr, "pesan kosong")
			return request{}, false
		}
		return request{"say", map[string]any{"text": text}, noOutput}, true
	case "director":
		return parseDirector(args, stderr)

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
	ctx, cancel := context.WithTimeout(context.Background(), waitFor(action))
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

// waitFor is how long a call may take: tts and image run a provider or a
// CLI on the server, so they get more than the quick calls.
func waitFor(action string) time.Duration {
	if action == "tts" || action == "image" || action == "visual-save" {
		return toolWait
	}
	if action == "fetch" || action == "transcribe" || action == "frames" || action == "export-pack" || strings.HasPrefix(action, "render-") {
		return renderWait
	}
	return callWait
}

// printField prints one string field of the JSON response.
func printField(field string) func([]byte, io.Writer) error {
	return func(data []byte, out io.Writer) error {
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			return err
		}
		v, _ := m[field].(string)
		_, err := fmt.Fprintln(out, v)
		return err
	}
}

func parseSkill(args []string, stderr io.Writer) (request, bool) {
	if len(args) != 2 || (args[0] != "show" && args[0] != "path") || strings.HasPrefix(args[1], "-") {
		usage(stderr, "pemakaian: openace skill <show|path> <nama>")
		return request{}, false
	}
	body := map[string]any{"name": args[1]}
	if args[0] == "show" {
		return request{"skill-show", body, func(data []byte, out io.Writer) error {
			var r struct {
				Content string `json:"content"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			_, err := io.WriteString(out, r.Content)
			return err
		}}, true
	}
	return request{"skill-path", body, func(data []byte, out io.Writer) error {
		var r struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, r.Path)
		return err
	}}, true
}

func parseTTS(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace tts --in <file> --out <file> [--voice <suara>] [--alignment <file>] | openace tts voices"
	if len(args) == 1 && args[0] == "voices" {
		return request{"tts-voices", map[string]any{}, func(data []byte, out io.Writer) error {
			var vs []struct {
				ID     string            `json:"id"`
				Name   string            `json:"name"`
				Labels map[string]string `json:"labels"`
			}
			if err := json.Unmarshal(data, &vs); err != nil {
				return err
			}
			for _, v := range vs {
				keys := make([]string, 0, len(v.Labels))
				for k := range v.Labels {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				pairs := make([]string, len(keys))
				for i, k := range keys {
					pairs[i] = k + "=" + v.Labels[k]
				}
				fmt.Fprintf(out, "%s\t%s\t%s\n", v.ID, v.Name, strings.Join(pairs, ","))
			}
			return nil
		}}, true
	}
	fs := newFlags("tts", stderr)
	in := fs.String("in", "", "file teks narasi")
	outF := fs.String("out", "", "file audio keluaran")
	voice := fs.String("voice", "", "suara: gemini:<Nama> atau id ElevenLabs")
	align := fs.String("alignment", "", "file alignment keluaran")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return request{}, false
	}
	if len(pos) > 0 || *in == "" || *outF == "" {
		usage(stderr, "%s", use)
		return request{}, false
	}
	return request{"tts", map[string]any{"in": *in, "out": *outF, "voice": *voice, "alignment": *align}, func(data []byte, out io.Writer) error {
		var r struct {
			Out     string  `json:"out"`
			Seconds float64 `json:"seconds"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s (%.1f dtk)\n", r.Out, r.Seconds)
		return err
	}}, true
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func parseImage(args []string, stderr io.Writer) (request, bool) {
	if len(args) == 1 && args[0] == "engines" {
		return request{"image-engines", map[string]any{}, func(data []byte, out io.Writer) error {
			var es []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Kind      string `json:"kind"`
				IsDefault bool   `json:"isDefault"`
			}
			if err := json.Unmarshal(data, &es); err != nil {
				return err
			}
			for _, e := range es {
				line := e.ID + "\t" + e.Name + "\t" + e.Kind
				if e.IsDefault {
					line += " *default"
				}
				fmt.Fprintln(out, line)
			}
			return nil
		}}, true
	}
	fs := newFlags("image", stderr)
	prompt := fs.String("prompt", "", "deskripsi gambar")
	outF := fs.String("out", "", "file gambar keluaran")
	size := fs.String("size", "", "ukuran, mis. 1080x1920")
	engine := fs.String("engine", "", "id mesin gambar")
	var refs listFlag
	fs.Var(&refs, "ref", "gambar referensi (boleh diulang)")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return request{}, false
	}
	if len(pos) > 0 || *prompt == "" || *outF == "" {
		usage(stderr, "pemakaian: openace image --prompt <teks> --out <file> [--ref <file>]... [--size WxH] [--engine <id>] | openace image engines")
		return request{}, false
	}
	if refs == nil {
		refs = listFlag{}
	}
	return request{"image", map[string]any{"prompt": *prompt, "out": *outF, "refs": []string(refs), "size": *size, "engine": *engine}, func(data []byte, out io.Writer) error {
		var r struct {
			Out    string `json:"out"`
			Engine string `json:"engine"`
			Model  string `json:"model"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s (%s/%s)\n", r.Out, r.Engine, r.Model)
		return err
	}}, true
}

func printAssets(data []byte, out io.Writer) error {
	var items []struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	for _, it := range items {
		fmt.Fprintf(out, "%s\t%s\t%s\tv%d\n", it.ID, it.Kind, it.Name, it.Version)
	}
	return nil
}

func parseAsset(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace asset <list|search|show|use|save> ..."
	if len(args) == 0 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "list", "search":
		fs := newFlags("asset "+sub, stderr)
		kind := fs.String("kind", "", "jenis aset")
		pos, err := parseFlags(fs, rest)
		if err != nil {
			return request{}, false
		}
		body := map[string]any{"kind": *kind}
		if sub == "list" {
			if len(pos) != 0 {
				usage(stderr, "pemakaian: openace asset list [--kind <k>]")
				return request{}, false
			}
			return request{"asset-list", body, printAssets}, true
		}
		q := strings.TrimSpace(strings.Join(pos, " "))
		if q == "" {
			usage(stderr, "pemakaian: openace asset search <kueri> [--kind <k>]")
			return request{}, false
		}
		body["query"] = q
		return request{"asset-search", body, printAssets}, true
	case "show":
		if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
			usage(stderr, "pemakaian: openace asset show <id>")
			return request{}, false
		}
		return request{"asset-show", map[string]any{"id": rest[0]}, func(data []byte, out io.Writer) error {
			var buf bytes.Buffer
			if err := json.Indent(&buf, bytes.TrimSpace(data), "", "  "); err != nil {
				return err
			}
			buf.WriteByte('\n')
			_, err := out.Write(buf.Bytes())
			return err
		}}, true
	case "use":
		fs := newFlags("asset use", stderr)
		ver := fs.String("version", "", "nomor versi (kosong: terbaru)")
		pos, err := parseFlags(fs, rest)
		if err != nil {
			return request{}, false
		}
		if len(pos) != 1 {
			usage(stderr, "pemakaian: openace asset use <id> [--version <n>]")
			return request{}, false
		}
		n := 0
		if *ver != "" {
			n, err = strconv.Atoi(*ver)
			if err != nil || n < 1 {
				usage(stderr, "asset use: --version harus bilangan bulat positif")
				return request{}, false
			}
		}
		return request{"asset-use", map[string]any{"id": pos[0], "version": n}, printField("dir")}, true
	case "save":
		fs := newFlags("asset save", stderr)
		kind := fs.String("kind", "", "jenis aset")
		name := fs.String("name", "", "nama aset")
		desc := fs.String("description", "", "deskripsi")
		tagsF := fs.String("tags", "", "tag dipisah koma")
		files, err := parseFlags(fs, rest)
		if err != nil {
			return request{}, false
		}
		if *kind == "" || *name == "" || len(files) == 0 {
			usage(stderr, "pemakaian: openace asset save --kind <k> --name <n> [--description <d>] [--tags a,b] <file>...")
			return request{}, false
		}
		tags := []string{}
		for _, t := range strings.Split(*tagsF, ",") {
			if t = strings.TrimSpace(t); t != "" {
				tags = append(tags, t)
			}
		}
		return request{"asset-save", map[string]any{"kind": *kind, "name": *name, "description": *desc, "tags": tags, "files": files}, func(data []byte, out io.Writer) error {
			var r struct {
				ID      string `json:"id"`
				Version int    `json:"version"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			_, err := fmt.Fprintf(out, "%s v%d (draf)\n", r.ID, r.Version)
			return err
		}}, true
	}
	usage(stderr, "asset: subperintah tak dikenal %q (list, search, show, use, save)", sub)
	return request{}, false
}

// parseProps checks that --props is a JSON object and returns it decoded.
func parseProps(raw string) (map[string]any, bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func parseRender(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace render video [--composition <id>] [--out <file>] [--props <json>] | " +
		"render still --composition <id> --out <file> [--frame <n>] [--props <json>] | " +
		"render frames [--in <video> | --composition <id>] [--at 1,5.5 | --count <n>] [--out <file>] | " +
		"render probe --in <file>"
	if len(args) == 0 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	sub, rest := args[0], args[1:]
	fs := newFlags("render "+sub, stderr)
	var comp, outF, props, in, at *string
	var frame, count *int
	switch sub {
	case "video", "still":
		comp = fs.String("composition", "", "id komposisi")
		outF = fs.String("out", "", "file keluaran")
		props = fs.String("props", "", "props JSON (objek)")
		if sub == "still" {
			frame = fs.Int("frame", 0, "nomor frame")
		}
	case "frames":
		in = fs.String("in", "", "video yang diambil framenya")
		comp = fs.String("composition", "", "id komposisi")
		at = fs.String("at", "", "detik, dipisah koma")
		count = fs.Int("count", 0, "jumlah frame merata")
		outF = fs.String("out", "", "file keluaran")
	case "probe":
		in = fs.String("in", "", "video yang diperiksa")
	default:
		usage(stderr, "%s", use)
		return request{}, false
	}
	pos, err := parseFlags(fs, rest)
	if err != nil {
		return request{}, false
	}
	if len(pos) > 0 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	if sub == "probe" {
		if *in == "" {
			usage(stderr, "pemakaian: openace render probe --in <file>")
			return request{}, false
		}
		return request{"render-probe", map[string]any{"in": *in}, func(data []byte, out io.Writer) error {
			var buf bytes.Buffer
			if err := json.Indent(&buf, bytes.TrimSpace(data), "", "  "); err != nil {
				return err
			}
			buf.WriteByte('\n')
			_, err := out.Write(buf.Bytes())
			return err
		}}, true
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	body := map[string]any{}
	if set["composition"] {
		body["composition"] = *comp
	}
	if set["out"] {
		body["out"] = *outF
	}
	if set["props"] {
		m, ok := parseProps(*props)
		if !ok {
			usage(stderr, "render: --props harus berupa objek JSON yang valid")
			return request{}, false
		}
		body["props"] = m
	}
	switch sub {
	case "still":
		if *comp == "" || *outF == "" {
			usage(stderr, "%s", use)
			return request{}, false
		}
		if set["frame"] {
			if *frame < 0 {
				usage(stderr, "render: --frame tidak boleh negatif")
				return request{}, false
			}
			body["frame"] = *frame
		}
	case "frames":
		if set["in"] && set["composition"] {
			usage(stderr, "render: --in dan --composition tidak boleh dipakai bersamaan")
			return request{}, false
		}
		if set["at"] && set["count"] {
			usage(stderr, "render: --at dan --count tidak boleh dipakai bersamaan")
			return request{}, false
		}
		if set["in"] {
			body["in"] = *in
		}
		if set["at"] {
			var secs []float64
			for _, p := range strings.Split(*at, ",") {
				v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
				if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
					usage(stderr, "render: --at harus daftar detik dipisah koma, mis. 1,5.5,10")
					return request{}, false
				}
				secs = append(secs, v)
			}
			body["at"] = secs
		}
		if set["count"] {
			if *count < 1 {
				usage(stderr, "render: --count harus 1 atau lebih")
				return request{}, false
			}
			body["count"] = *count
		}
	}
	if sub == "video" {
		return request{"render-video", body, func(data []byte, out io.Writer) error {
			var r struct {
				Out     string  `json:"out"`
				Seconds float64 `json:"seconds"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			_, err := fmt.Fprintf(out, "%s\t%g\n", r.Out, r.Seconds)
			return err
		}}, true
	}
	return request{"render-" + sub, body, printField("out")}, true
}

func parseFetch(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace fetch <url> [--meta] [--transcript] [--video] [--lang <kode>]"
	fs := newFlags("fetch", stderr)
	meta := fs.Bool("meta", false, "ambil metadata")
	transcript := fs.Bool("transcript", false, "ambil transkrip")
	video := fs.Bool("video", false, "unduh video")
	lang := fs.String("lang", "", "bahasa transkrip")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return request{}, false
	}
	if len(pos) != 1 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	if u := strings.ToLower(pos[0]); !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		usage(stderr, "fetch: URL harus diawali http:// atau https://")
		return request{}, false
	}
	m, t, v := *meta, *transcript, *video
	if !m && !t && !v {
		m, t, v = true, true, true
	}
	body := map[string]any{"url": pos[0], "meta": m, "transcript": t, "video": v, "lang": *lang}
	return request{"fetch", body, func(data []byte, out io.Writer) error {
		var r struct {
			Dir        string `json:"dir"`
			Transcript string `json:"transcript"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s\ntranscript: %s\n", r.Dir, r.Transcript)
		return err
	}}, true
}

func parseTranscribe(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace transcribe <file> [--lang <kode>]"
	fs := newFlags("transcribe", stderr)
	lang := fs.String("lang", "", "bahasa transkrip")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return request{}, false
	}
	if len(pos) != 1 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	f := pos[0]
	if !relPath("transcribe", f, stderr) {
		return request{}, false
	}
	return request{"transcribe", map[string]any{"file": f, "lang": *lang}, printField("dir")}, true
}

func parseExport(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace export pack --platform <id> [--video <file>] [--slides <glob>] [--alignment <file>]"
	if len(args) == 0 || args[0] != "pack" {
		usage(stderr, "%s", use)
		return request{}, false
	}
	fs := newFlags("export pack", stderr)
	platform := fs.String("platform", "", "youtube-shorts|instagram|facebook|tiktok")
	video := fs.String("video", "", "video sumber (default renders/video.mp4)")
	slides := fs.String("slides", "", "pola slide (default slides/*.png)")
	alignment := fs.String("alignment", "", "alignment kata (default audio/alignment.json)")
	pos, err := parseFlags(fs, args[1:])
	if err != nil {
		return request{}, false
	}
	if len(pos) > 0 || strings.TrimSpace(*platform) == "" {
		usage(stderr, "%s", use)
		return request{}, false
	}
	body := map[string]any{"platform": strings.TrimSpace(*platform)}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for name, v := range map[string]string{"video": *video, "slides": *slides, "alignment": *alignment} {
		if !set[name] {
			continue
		}
		if strings.TrimSpace(v) == "" {
			usage(stderr, "export pack: --%s tidak boleh kosong", name)
			return request{}, false
		}
		body[name] = v
	}
	return request{"export-pack", body, printIndented}, true
}

// printIndented prints the JSON response indented.
func printIndented(data []byte, out io.Writer) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, bytes.TrimSpace(data), "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err := out.Write(buf.Bytes())
	return err
}

func parseDirector(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace director <status | retry <tahap> --note <catatan> | answer <tahap> <jawaban>>"
	if len(args) == 0 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "status":
		if len(rest) != 0 {
			usage(stderr, "%s", use)
			return request{}, false
		}
		return request{"director-status", map[string]any{}, func(data []byte, out io.Writer) error {
			var r struct {
				Tasks []struct {
					Stage    string `json:"stage"`
					RoleName string `json:"roleName"`
					Status   string `json:"status"`
					Note     string `json:"note"`
				} `json:"tasks"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			for _, t := range r.Tasks {
				line := t.Stage + " · " + t.RoleName + " · " + t.Status
				if t.Note != "" {
					line += " · " + t.Note
				}
				fmt.Fprintln(out, line)
			}
			return nil
		}}, true
	case "retry":
		fs := newFlags("director retry", stderr)
		note := fs.String("note", "", "catatan untuk pengulangan")
		pos, err := parseFlags(fs, rest)
		if err != nil {
			return request{}, false
		}
		if len(pos) != 1 {
			usage(stderr, "pemakaian: openace director retry <tahap> --note <catatan>")
			return request{}, false
		}
		if strings.TrimSpace(*note) == "" {
			usage(stderr, "--note wajib diisi")
			return request{}, false
		}
		return request{"director-retry", map[string]any{"stage": pos[0], "note": *note}, noOutput}, true
	case "answer":
		text := ""
		if len(rest) >= 2 {
			text = strings.TrimSpace(strings.Join(rest[1:], " "))
		}
		if len(rest) < 2 || text == "" || strings.HasPrefix(rest[0], "-") {
			usage(stderr, "pemakaian: openace director answer <tahap> <jawaban>")
			return request{}, false
		}
		return request{"director-answer", map[string]any{"stage": rest[0], "text": text}, noOutput}, true
	}
	usage(stderr, "director: subperintah tak dikenal %q (status, retry, answer)", sub)
	return request{}, false
}

// relPath checks that p is a non-empty path relative to the production
// folder with no .. segment; otherwise it prints why and returns false.
func relPath(cmd, p string, stderr io.Writer) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") || filepath.IsAbs(p) {
		usage(stderr, "%s: path harus relatif terhadap folder produksi", cmd)
		return false
	}
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			usage(stderr, "%s: path tidak boleh berisi ..", cmd)
			return false
		}
	}
	return true
}

// relList splits a comma list (spaces trimmed, empties dropped) and checks
// every item with relPath. It needs at least one item.
func relList(cmd, flagName, v string, stderr io.Writer) ([]string, bool) {
	items := []string{}
	for _, it := range strings.Split(v, ",") {
		if it = strings.TrimSpace(it); it != "" {
			if !relPath(cmd, it, stderr) {
				return nil, false
			}
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		usage(stderr, "%s: --%s wajib diisi", cmd, flagName)
		return nil, false
	}
	return items, true
}

func parseFrames(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace frames <video> [--count N]"
	fs := newFlags("frames", stderr)
	count := fs.Int("count", 0, "jumlah frame merata")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return request{}, false
	}
	if len(pos) != 1 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == "count" })
	if set && *count < 1 {
		usage(stderr, "frames: --count harus 1 atau lebih")
		return request{}, false
	}
	if !relPath("frames", pos[0], stderr) {
		return request{}, false
	}
	return request{"frames", map[string]any{"in": pos[0], "count": *count}, func(data []byte, out io.Writer) error {
		var r struct {
			Dir   string   `json:"dir"`
			Files []string `json:"files"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		fmt.Fprintln(out, r.Dir)
		for _, f := range r.Files {
			fmt.Fprintln(out, f)
		}
		return nil
	}}, true
}

func printCheck(data []byte, out io.Writer) error {
	var r struct {
		Status    string `json:"status"`
		Result    string `json:"result"`
		EntryName string `json:"entryName"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	var err error
	switch {
	case r.Status != "sudah":
		_, err = fmt.Fprintln(out, "baru")
	case r.Result == "same":
		_, err = fmt.Fprintf(out, "sudah dianalisis: sama dengan %s\n", r.EntryName)
	default:
		_, err = fmt.Fprintf(out, "sudah dianalisis: tersimpan sebagai %s\n", r.EntryName)
	}
	return err
}

func printSkip(data []byte, out io.Writer) error {
	var r struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "dilewati: sama dengan %s\n", r.Name)
	return err
}

func printIDName(data []byte, out io.Writer) error {
	var r struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "%s\t%s\n", r.ID, r.Name)
	return err
}

// parseMaster handles `openace copywriting ...` and `openace visual ...`:
// check, list, save and skip against the master data libraries.
func parseMaster(cmd string, args []string, stderr io.Writer) (request, bool) {
	use := "pemakaian: openace " + cmd + " <check|list|save|skip> ..."
	if len(args) == 0 {
		usage(stderr, "%s", use)
		return request{}, false
	}
	sub, rest := args[0], args[1:]
	name := cmd + " " + sub
	fs := newFlags(name, stderr)
	str := map[string]*string{}
	flags := func(names ...string) {
		for _, n := range names {
			str[n] = fs.String(n, "", n)
		}
	}
	switch sub {
	case "check":
	case "list":
		flags()
	case "save":
		if cmd == "copywriting" {
			flags("source", "name", "language", "signature", "format", "transcript")
		} else {
			flags("name", "summary", "family", "art-style", "signature", "style", "sources", "frames")
		}
	case "skip":
		flags("source", "same-as")
	default:
		usage(stderr, "%s: subperintah tak dikenal %q (check, list, save, skip)", cmd, sub)
		return request{}, false
	}
	var sigs *bool
	if sub == "list" {
		sigs = fs.Bool("signatures", false, "tampilkan signature")
	}
	pos, err := parseFlags(fs, rest)
	if err != nil {
		return request{}, false
	}
	switch sub {
	case "check":
		if len(pos) != 1 || strings.HasPrefix(pos[0], "-") || !relPath(name, pos[0], stderr) {
			if len(pos) != 1 {
				usage(stderr, "pemakaian: openace %s check <folder>", cmd)
			}
			return request{}, false
		}
		return request{cmd + "-check", map[string]any{"source": pos[0]}, printCheck}, true
	case "list":
		if len(pos) != 0 {
			usage(stderr, "pemakaian: openace %s list [--signatures]", cmd)
			return request{}, false
		}
		if *sigs {
			return request{cmd + "-list", map[string]any{}, printIndented}, true
		}
		return request{cmd + "-list", map[string]any{}, func(data []byte, out io.Writer) error {
			var items []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(data, &items); err != nil {
				return err
			}
			for _, it := range items {
				fmt.Fprintf(out, "%s\t%s\n", it.ID, it.Name)
			}
			return nil
		}}, true
	}
	if len(pos) != 0 {
		usage(stderr, "pemakaian: openace %s %s ...", cmd, sub)
		return request{}, false
	}
	for n, v := range str {
		if strings.TrimSpace(*v) == "" {
			usage(stderr, "%s: --%s wajib diisi", name, n)
			return request{}, false
		}
	}
	body := map[string]any{}
	pathFlag := map[string]bool{"source": sub == "save", "signature": true, "format": true, "transcript": true, "style": true}
	for n, v := range str {
		if pathFlag[n] && !relPath(name, *v, stderr) {
			return request{}, false
		}
	}
	switch {
	case sub == "skip":
		srcs, ok := relList(name, "source", *str["source"], stderr)
		if !ok {
			return request{}, false
		}
		return request{cmd + "-skip", map[string]any{"sources": srcs, "sameAs": *str["same-as"]}, printSkip}, true
	case cmd == "copywriting":
		for _, n := range []string{"source", "name", "language", "signature", "format", "transcript"} {
			body[n] = *str[n]
		}
		return request{"copywriting-save", body, printIDName}, true
	}
	for _, n := range []string{"name", "summary", "family", "signature", "style"} {
		body[n] = *str[n]
	}
	body["artStyle"] = *str["art-style"]
	var ok bool
	if body["sources"], ok = relList(name, "sources", *str["sources"], stderr); !ok {
		return request{}, false
	}
	if body["frames"], ok = relList(name, "frames", *str["frames"], stderr); !ok {
		return request{}, false
	}
	return request{"visual-save", body, printIDName}, true
}

// parsePlan handles `openace plan save --file plan/plan.json`.
func parsePlan(args []string, stderr io.Writer) (request, bool) {
	const use = "pemakaian: openace plan save --file plan/plan.json"
	if len(args) == 0 || args[0] != "save" {
		usage(stderr, "%s", use)
		return request{}, false
	}
	fs := newFlags("plan save", stderr)
	file := fs.String("file", "", "file rencana")
	pos, err := parseFlags(fs, args[1:])
	if err != nil {
		return request{}, false
	}
	if len(pos) != 0 || *file == "" {
		usage(stderr, "%s", use)
		return request{}, false
	}
	if !relPath("plan save", *file, stderr) {
		return request{}, false
	}
	return request{"plan-save", map[string]any{"file": *file}, func(data []byte, out io.Writer) error {
		var r struct {
			Saved int `json:"saved"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "tersimpan: %d konten\n", r.Saved)
		return err
	}}, true
}
