package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"openace/internal/proc"
)

// ErrNoFFmpeg is audio extraction asked for without ffmpeg.
var ErrNoFFmpeg = errors.New("ffmpeg is needed to transcribe audio; install ffmpeg or set up Remotion")

// ErrNotSingleVideo is a link to a playlist, channel or other list rather
// than one video.
var ErrNotSingleVideo = errors.New("the link must point to a single video, not a playlist or channel")

// ErrLive is a link to a live stream, or to one that has not started: it
// has no fixed length to check or download.
var ErrLive = errors.New("a live stream cannot be fetched; wait until it ends")

// ErrBadCaptionKey is a caption language key that is not a plain
// [A-Za-z0-9_-] name (yt-dlp reads --sub-langs as regexes, and the key
// ends up in the file name).
var ErrBadCaptionKey = errors.New("invalid subtitle language code")

// captionKeyRe is the shape a caption key must have: no regex syntax, no
// "-" exclusion prefix, no path parts.
var captionKeyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

// validCaptionKey reports whether key is safe for --sub-langs and as part
// of a file name ("all", which selects every track, is not).
func validCaptionKey(key string) bool {
	return captionKeyRe.MatchString(key) && !strings.EqualFold(key, "all")
}

// Format selections and limits passed to yt-dlp.
const (
	videoFormatFFmpeg   = "bv*[ext=mp4][height<=1920]+ba[ext=m4a]/b[ext=mp4]/bv*+ba/b"
	videoFormatNoFFmpeg = "b[ext=mp4]/b"
	videoMaxFilesize    = "500M"
)

// baseArgs start every yt-dlp command.
var baseArgs = []string{"--ignore-config", "--no-playlist", "--no-cookies-from-browser", "--no-warnings", "--newline"}

// Meta is a video's metadata. It marshals as meta.json; Subtitles and
// AutoCaptions (language key → has a track) are only for PickCaption.
type Meta struct {
	URL          string   `json:"url"`
	WebpageURL   string   `json:"webpageUrl"`
	Platform     string   `json:"platform"`
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Creator      string   `json:"creator"`
	CreatorURL   string   `json:"creatorUrl"`
	UploadDate   string   `json:"uploadDate"`
	Duration     float64  `json:"duration"`
	ViewCount    int64    `json:"viewCount"`
	LikeCount    int64    `json:"likeCount"`
	CommentCount int64    `json:"commentCount"`
	Language     string   `json:"language"`
	Tags         []string `json:"tags"`
	Hashtags     []string `json:"hashtags"`
	FetchedAt    string   `json:"fetchedAt"`

	Subtitles    map[string]bool `json:"-"`
	AutoCaptions map[string]bool `json:"-"`
}

// Error is a yt-dlp run that failed; Stderr is its last non-empty stderr
// line (typically "ERROR: …").
type Error struct {
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	if e.Stderr != "" {
		return "yt-dlp failed: " + e.Stderr
	}
	return "yt-dlp failed: " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// Runner runs yt-dlp. Every command is in its own process group, without
// OPENACE_* variables, and its whole process tree is ended when ctx ends.
type Runner struct {
	// Bin is the yt-dlp executable.
	Bin string
	// FFmpegDir holds ffmpeg and ffprobe; "" means there is no ffmpeg.
	FFmpegDir string
}

// args builds a full argument list: the fixed flags, --ffmpeg-location
// when there is ffmpeg, extra, then "--" and the URL last so the URL can
// never be read as a flag.
func (r *Runner) args(url string, extra ...string) []string {
	a := append([]string{}, baseArgs...)
	if r.FFmpegDir != "" {
		a = append(a, "--ffmpeg-location", r.FFmpegDir)
	}
	a = append(a, extra...)
	return append(a, "--", url)
}

// run runs yt-dlp with args in dir. Stdout goes to stdout if set, and line
// by line to onLine if set. A failure is an *Error, or ctx's error once ctx
// has ended.
func (r *Runner) run(ctx context.Context, dir string, stdout *bytes.Buffer, onLine func(string), args []string) error {
	cmd := proc.Command(ctx, r.Bin, args...)
	cmd.Dir = dir
	errs := &lastLine{}
	switch {
	case onLine != nil:
		cmd.Stdout = &lineWriter{fn: onLine}
	case stdout != nil:
		cmd.Stdout = stdout
	}
	cmd.Stderr = errs
	err := cmd.Run()
	if lw, ok := cmd.Stdout.(*lineWriter); ok {
		lw.flush()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return &Error{Stderr: errs.last(), Err: err}
	}
	return nil
}

// Meta reads the video's metadata (yt-dlp -J). url is kept as Meta.URL; the
// raw JSON is returned as well.
func (r *Runner) Meta(ctx context.Context, url string) (Meta, json.RawMessage, error) {
	var out bytes.Buffer
	if err := r.run(ctx, "", &out, nil, r.args(url, "-J", "--flat-playlist")); err != nil {
		return Meta{}, nil, err
	}
	raw := json.RawMessage(bytes.TrimSpace(out.Bytes()))
	m, err := parseMeta(raw)
	if err != nil {
		return Meta{}, nil, err
	}
	m.URL = url
	m.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	return m, raw, nil
}

// ytInfo is the part of yt-dlp's -J output that is used.
type ytInfo struct {
	Type         string           `json:"_type"`
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Description  string           `json:"description"`
	Uploader     string           `json:"uploader"`
	Channel      string           `json:"channel"`
	Creator      string           `json:"creator"`
	Creators     []string         `json:"creators"`
	UploaderURL  string           `json:"uploader_url"`
	ChannelURL   string           `json:"channel_url"`
	UploadDate   string           `json:"upload_date"`
	Duration     float64          `json:"duration"`
	ViewCount    int64            `json:"view_count"`
	LikeCount    int64            `json:"like_count"`
	CommentCount int64            `json:"comment_count"`
	Tags         []string         `json:"tags"`
	WebpageURL   string           `json:"webpage_url"`
	ExtractorKey string           `json:"extractor_key"`
	Language     string           `json:"language"`
	IsLive       bool             `json:"is_live"`
	LiveStatus   string           `json:"live_status"`
	Subtitles    map[string][]any `json:"subtitles"`
	AutoCaptions map[string][]any `json:"automatic_captions"`
}

func parseMeta(raw []byte) (Meta, error) {
	var in ytInfo
	if err := json.Unmarshal(raw, &in); err != nil {
		return Meta{}, fmt.Errorf("could not read the yt-dlp metadata: %w", err)
	}
	// A playlist, channel or redirect (--no-playlist does not stop a
	// playlist-only link) has no single duration and would download many.
	if in.Type != "" && in.Type != "video" {
		return Meta{}, ErrNotSingleVideo
	}
	// A live or upcoming stream has no duration to hold to the limit.
	if in.IsLive || in.LiveStatus == "is_live" || in.LiveStatus == "is_upcoming" {
		return Meta{}, ErrLive
	}
	creator := firstNonEmpty(in.Uploader, in.Channel, in.Creator)
	if creator == "" && len(in.Creators) > 0 {
		creator = in.Creators[0]
	}
	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}
	return Meta{
		WebpageURL:   in.WebpageURL,
		Platform:     platformFrom(in.ExtractorKey),
		ID:           in.ID,
		Title:        in.Title,
		Description:  in.Description,
		Creator:      creator,
		CreatorURL:   firstNonEmpty(in.UploaderURL, in.ChannelURL),
		UploadDate:   in.UploadDate,
		Duration:     in.Duration,
		ViewCount:    in.ViewCount,
		LikeCount:    in.LikeCount,
		CommentCount: in.CommentCount,
		Language:     strings.TrimSpace(in.Language),
		Tags:         tags,
		Hashtags:     hashtags(in.Description, in.Title),
		Subtitles:    trackSet(in.Subtitles),
		AutoCaptions: trackSet(in.AutoCaptions),
	}, nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// trackSet keeps the languages that have at least one format.
func trackSet(m map[string][]any) map[string]bool {
	out := map[string]bool{}
	for k, formats := range m {
		if len(formats) > 0 {
			out[k] = true
		}
	}
	return out
}

// platformFrom maps yt-dlp's extractor_key to youtube, tiktok or
// instagram (YoutubeTab, VMTiktok and the like included); any other key is
// lower-cased.
func platformFrom(key string) string {
	k := strings.ToLower(key)
	for _, p := range []string{"youtube", "tiktok", "instagram"} {
		if strings.Contains(k, p) {
			return p
		}
	}
	return k
}

// hashtagRe finds #words not glued to a preceding word, URL or entity.
var hashtagRe = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_&/#])(#[\p{L}\p{N}_]+)`)

// hashtags lists the #words in texts in order, without duplicates (case
// ignored) and without number-only ones like "#12".
func hashtags(texts ...string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range texts {
		for _, m := range hashtagRe.FindAllStringSubmatch(t, -1) {
			tag := m[1]
			if strings.IndexFunc(tag[1:], func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
				continue
			}
			k := strings.ToLower(tag)
			if !seen[k] {
				seen[k] = true
				out = append(out, tag)
			}
		}
	}
	return out
}

// maxIDLen bounds the id part of a folder name.
const maxIDLen = 64

// FolderName is "<platform>-<id>" with both parts reduced to [A-Za-z0-9_-]
// and the id to 64 characters. An id with nothing left becomes the first
// 12 hex digits of the SHA-256 of the page URL, so it stays stable.
func FolderName(m Meta) string {
	platform := sanitizeName(m.Platform)
	if platform == "" {
		platform = "video"
	}
	id := sanitizeName(m.ID)
	if len(id) > maxIDLen {
		id = id[:maxIDLen]
	}
	if id == "" {
		h := sha256.Sum256([]byte(firstNonEmpty(m.WebpageURL, m.URL)))
		id = hex.EncodeToString(h[:6])
	}
	return platform + "-" + id
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && (r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Captions downloads one caption track (key from PickCaption; auto picks
// automatic captions) as VTT into dir and returns its path,
// dir/captions.<key>.vtt. A key that is not a plain [A-Za-z0-9_-] name is
// ErrBadCaptionKey.
func (r *Runner) Captions(ctx context.Context, url, key string, auto bool, dir string) (string, error) {
	if !validCaptionKey(key) {
		return "", ErrBadCaptionKey
	}
	write := "--write-subs"
	if auto {
		write = "--write-auto-subs"
	}
	args := r.args(url, write, "--skip-download", "--sub-langs", key, "--sub-format", "vtt",
		"-o", filepath.Join(dir, "captions.%(ext)s"))
	if err := r.run(ctx, dir, nil, nil, args); err != nil {
		return "", err
	}
	// yt-dlp names a subtitle <output stem>.<key>.<ext>.
	p := filepath.Join(dir, "captions."+key+".vtt")
	if !isRegular(p) {
		return "", errors.New("the subtitles were not downloaded")
	}
	return p, nil
}

// Audio downloads the audio as MP3 into dir (for speech to text) and
// returns its path. It needs ffmpeg: without it, ErrNoFFmpeg.
func (r *Runner) Audio(ctx context.Context, url, dir string) (string, error) {
	if r.FFmpegDir == "" {
		return "", ErrNoFFmpeg
	}
	args := r.args(url, "-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "5",
		"-o", filepath.Join(dir, "audio.%(ext)s"))
	if err := r.run(ctx, dir, nil, nil, args); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "audio.mp3")
	if !isRegular(p) {
		return "", errors.New("the audio was not downloaded")
	}
	return p, nil
}

// progressRe reads yt-dlp's "[download]  42.7% of …" lines.
var progressRe = regexp.MustCompile(`^\[download\]\s+(\d+(?:\.\d+)?)%`)

// Video downloads the video into dir as video.mp4 (video.webm or another
// container only when no MP4 is available without ffmpeg) and returns its
// path. onProgress, if set, gets rising percentages ending at 100. A video
// over --max-filesize is skipped by yt-dlp and reported as an error.
func (r *Runner) Video(ctx context.Context, url, dir string, onProgress func(percent int)) (string, error) {
	format := []string{"-f", videoFormatNoFFmpeg}
	if r.FFmpegDir != "" {
		format = []string{"-f", videoFormatFFmpeg, "--merge-output-format", "mp4"}
	}
	extra := append(format, "--max-filesize", videoMaxFilesize, "-o", filepath.Join(dir, "video.%(ext)s"))
	last := -1
	report := func(p int) {
		if onProgress != nil && p > last {
			last = p
			onProgress(p)
		}
	}
	onLine := func(line string) {
		m := progressRe.FindStringSubmatch(line)
		if m == nil {
			return
		}
		f, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return
		}
		// A merged download is two streams, each 0→100%: never go back, and
		// keep 100 for the end.
		report(min(99, int(f)))
	}
	if err := r.run(ctx, dir, nil, onLine, r.args(url, extra...)); err != nil {
		return "", err
	}
	p := findVideo(dir)
	if p == "" {
		return "", errors.New("the video was not downloaded; it may be larger than 500 MB")
	}
	report(100)
	return p, nil
}

// findVideo returns dir/video.mp4, else dir/video.webm, else another
// finished dir/video.* file, else "".
func findVideo(dir string) string {
	for _, ext := range []string{"mp4", "webm"} {
		if p := filepath.Join(dir, "video."+ext); isRegular(p) {
			return p
		}
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "video.*"))
	for _, p := range matches {
		switch filepath.Ext(p) {
		case ".part", ".ytdl", ".temp", ".tmp":
			continue
		}
		if strings.Count(filepath.Base(p), ".") == 1 && isRegular(p) {
			return p
		}
	}
	return ""
}

func isRegular(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// lineWriter splits written bytes into lines for fn.
type lineWriter struct {
	fn  func(string)
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexAny(w.buf, "\r\n")
		if i < 0 {
			break
		}
		if line := string(w.buf[:i]); line != "" {
			w.fn(line)
		}
		w.buf = w.buf[i+1:]
	}
	if len(w.buf) > 64<<10 { // a runaway line without newline
		w.flush()
	}
	return len(p), nil
}

func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.fn(string(w.buf))
		w.buf = w.buf[:0]
	}
}

// lastLine keeps the last non-empty line written to it.
type lastLine struct {
	lw   *lineWriter
	line string
}

func (l *lastLine) Write(p []byte) (int, error) {
	if l.lw == nil {
		l.lw = &lineWriter{fn: func(s string) {
			if s = strings.TrimSpace(s); s != "" {
				l.line = s
			}
		}}
	}
	return l.lw.Write(p)
}

func (l *lastLine) last() string {
	if l.lw != nil {
		l.lw.flush()
	}
	return l.line
}
