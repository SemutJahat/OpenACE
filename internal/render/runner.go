package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Request is one render.mjs invocation.
type Request struct {
	Mode        string // video|still|stills
	Composition string
	Out, OutDir string
	Frame       int
	Frames      []int
	Scale       float64
	InputProps  json.RawMessage
	// TmpDir holds the per-run Remotion bundle (removed when Run returns);
	// "" puts it in the production folder.
	TmpDir string
	// GPU asks render.mjs for hardware encoding and GPU drawing in Chrome.
	// It only takes effect on macOS.
	GPU bool
}

type Progress struct {
	Stage   string
	Percent int
}

type Result struct {
	DurationInFrames, FPS, Width, Height int
	Files                                []string
}

// RenderError carries the message of a failed render.
type RenderError struct{ Msg string }

func (e RenderError) Error() string { return e.Msg }

type renderArgs struct {
	Mode        string          `json:"mode"`
	Entry       string          `json:"entry"`
	PublicDir   string          `json:"publicDir"`
	BundleDir   string          `json:"bundleDir"`
	Composition string          `json:"composition,omitempty"`
	Out         string          `json:"out,omitempty"`
	OutDir      string          `json:"outDir,omitempty"`
	Frame       int             `json:"frame"`
	Frames      []int           `json:"frames,omitempty"`
	Scale       float64         `json:"scale,omitempty"`
	InputProps  json.RawMessage `json:"inputProps"`
	GPU         bool            `json:"gpu,omitempty"`
}

type renderLine struct {
	Type             string   `json:"type"`
	Stage            string   `json:"stage"`
	Progress         float64  `json:"progress"`
	Message          string   `json:"message"`
	DurationInFrames int      `json:"durationInFrames"`
	FPS              int      `json:"fps"`
	Width            int      `json:"width"`
	Height           int      `json:"height"`
	Files            []string `json:"files"`
}

type tailBuf struct {
	mu    sync.Mutex
	max   int
	lines []string
}

func (t *tailBuf) add(l string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if strings.TrimSpace(l) == "" {
		return
	}
	t.lines = append(t.lines, l)
	if len(t.lines) > t.max {
		t.lines = t.lines[len(t.lines)-t.max:]
	}
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, "\n")
}

// Run renders through scripts/render.mjs in the shared template folder, using
// the production's own remotion/src entry and remotion/public media.
func (m *Manager) Run(ctx context.Context, prodDir string, req Request, onProgress func(Progress)) (Result, error) {
	absProd, err := filepath.Abs(prodDir)
	if err != nil {
		return Result{}, err
	}
	props := req.InputProps
	if len(props) == 0 {
		props = json.RawMessage(`{}`)
	}
	// Remotion's bundle (about 40 MB, plus a link to public) goes in a
	// folder of this run, never in $TMPDIR where nothing would delete it.
	parent, prefix := req.TmpDir, "bundle-"
	if parent == "" {
		parent, prefix = absProd, ".openace-bundle-"
	}
	bundleDir, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return Result{}, err
	}
	// Removed only after Run below has killed every process of the render.
	defer os.RemoveAll(bundleDir)
	arg, err := json.Marshal(renderArgs{
		Mode:        req.Mode,
		Entry:       filepath.Join(absProd, "remotion", "src", "index.ts"),
		PublicDir:   filepath.Join(absProd, "remotion", "public"),
		BundleDir:   bundleDir,
		Composition: req.Composition,
		Out:         req.Out,
		OutDir:      req.OutDir,
		Frame:       req.Frame,
		Frames:      req.Frames,
		Scale:       req.Scale,
		InputProps:  props,
		GPU:         req.GPU,
	})
	if err != nil {
		return Result{}, err
	}
	node, err := m.nodePath()
	if err != nil {
		return Result{}, ErrNoNode
	}
	dir := m.templateDir()
	cmd := m.command(ctx, dir, node, filepath.Join(dir, "scripts", "render.mjs"), string(arg))

	var (
		res     Result
		done    bool
		errMsg  string
		stderr  = &tailBuf{max: 20}
		outW    = &lineWriter{}
		errW    = &lineWriter{fn: stderr.add}
		handled = func(line string) {
			var l renderLine
			if json.Unmarshal([]byte(line), &l) != nil {
				stderr.add(line) // stray non-JSON stdout is useful context on failure
				return
			}
			switch l.Type {
			case "progress":
				if onProgress != nil {
					p := int(math.Round(l.Progress * 100))
					onProgress(Progress{Stage: l.Stage, Percent: max(0, min(100, p))})
				}
			case "done":
				done = true
				res = Result{l.DurationInFrames, l.FPS, l.Width, l.Height, l.Files}
			case "error":
				errMsg = l.Message
			}
		}
	)
	outW.fn = handled
	cmd.Stdout, cmd.Stderr = outW, errW
	runErr := cmd.Run()
	outW.Flush()
	errW.Flush()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return Result{}, ctxErr
	}
	if errMsg != "" {
		return Result{}, RenderError{Msg: errMsg}
	}
	if runErr != nil || !done {
		msg := "render gagal"
		if runErr != nil {
			msg += ": " + runErr.Error()
		} else {
			msg += ": render berakhir tanpa hasil"
		}
		if tail := stderr.String(); tail != "" {
			msg = "render gagal: " + tail
		}
		return Result{}, RenderError{Msg: msg}
	}
	return res, nil
}

func (m *Manager) remotionBin() string {
	return filepath.Join(m.templateDir(), "node_modules", ".bin", "remotion")
}

// Probe runs ffprobe (bundled with Remotion) on a media file.
func (m *Manager) Probe(ctx context.Context, file string) (Probe, error) {
	stderr := &tailBuf{max: 20}
	ew := &lineWriter{fn: stderr.add}
	cmd := m.command(ctx, m.templateDir(), m.remotionBin(), "ffprobe", "-v", "error",
		"-print_format", "json", "-show_streams", "-show_format", file)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, ew
	err := cmd.Run()
	ew.Flush()
	if err != nil {
		if ctx.Err() != nil {
			return Probe{}, ctx.Err()
		}
		return Probe{}, fmt.Errorf("ffprobe gagal: %s", firstNonEmpty(stderr.String(), err.Error()))
	}
	var raw struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			RFrameRate   string `json:"r_frame_rate"`
			AvgFrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal([]byte(out.String()), &raw); err != nil {
		return Probe{}, fmt.Errorf("keluaran ffprobe tidak valid: %w", err)
	}
	var p Probe
	p.Seconds, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	for _, s := range raw.Streams {
		switch s.CodecType {
		case "video":
			if p.VideoCodec == "" {
				p.VideoCodec, p.Width, p.Height = s.CodecName, s.Width, s.Height
				p.FPS = parseRate(s.RFrameRate)
				if p.FPS == 0 {
					p.FPS = parseRate(s.AvgFrameRate)
				}
			}
		case "audio":
			if p.AudioCodec == "" {
				p.AudioCodec = s.CodecName
			}
		}
	}
	return p, nil
}

// Probe is the subset of ffprobe output the tools use.
type Probe struct {
	Seconds                float64
	Width, Height          int
	FPS                    float64
	VideoCodec, AudioCodec string
}

func parseRate(s string) float64 {
	num, den, ok := strings.Cut(s, "/")
	if !ok {
		f, _ := strconv.ParseFloat(s, 64)
		return f
	}
	n, _ := strconv.ParseFloat(num, 64)
	d, _ := strconv.ParseFloat(den, 64)
	if d == 0 {
		return 0
	}
	return n / d
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// VideoFrames extracts one 270px-wide PNG per timestamp into dir as frame-<i>.png.
func (m *Manager) VideoFrames(ctx context.Context, file string, at []float64, dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var outs []string
	for i, t := range at {
		out := filepath.Join(dir, "frame-"+strconv.Itoa(i)+".png")
		if err := os.Remove(out); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		stderr := &tailBuf{max: 20}
		ew := &lineWriter{fn: stderr.add}
		cmd := m.command(ctx, m.templateDir(), m.remotionBin(), "ffmpeg",
			"-ss", strconv.FormatFloat(t, 'f', -1, 64), "-i", file,
			"-frames:v", "1", "-vf", "scale=270:-2", "-y", out)
		cmd.Stdout, cmd.Stderr = ew, ew
		err := cmd.Run()
		ew.Flush()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("ffmpeg gagal: %s", firstNonEmpty(stderr.String(), err.Error()))
		}
		if st, err := os.Stat(out); err != nil || st.Size() == 0 {
			return nil, errors.New("ffmpeg tidak menghasilkan frame pada detik " + strconv.FormatFloat(t, 'f', -1, 64))
		}
		outs = append(outs, out)
	}
	return outs, nil
}
