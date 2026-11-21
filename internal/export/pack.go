package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrTooLong       = errors.New("video melebihi batas durasi")
	ErrNeedVideo     = errors.New("paket butuh video")
	ErrNoMedia       = errors.New("tidak ada video atau slide untuk dipaketkan")
	ErrTooManySlides = errors.New("terlalu banyak slide")
	ErrNotRegular    = errors.New("folder paket berisi file yang bukan file biasa")
)

const (
	maxSlides    = 20
	manifestName = "files.json"
	postName     = "post.json"
	videoName    = "video.mp4"
)

// Media is the source material for a package. Paths are absolute and already
// validated by the caller.
type Media struct {
	Video        string
	VideoSeconds float64
	Slides       []string
	Alignment    []byte
}

// FileInfo is one entry of files.json.
type FileInfo struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Manifest is files.json.
type Manifest struct {
	Platform string     `json:"platform"`
	Files    []FileInfo `json:"files"`
	Seconds  float64    `json:"seconds,omitempty"`
	SRT      bool       `json:"srt"`
	PackedAt time.Time  `json:"packedAt"`
}

// sentinel carries an exact message while matching a package sentinel.
type sentinel struct {
	msg string
	err error
}

func (e sentinel) Error() string { return e.msg }
func (e sentinel) Unwrap() error { return e.err }

type notRegularError struct{ name string }

func (e notRegularError) Error() string {
	return "folder paket berisi " + e.name + " yang bukan file biasa"
}
func (e notRegularError) Unwrap() error { return ErrNotRegular }

// Pack assembles the package for platform into dir (export/<platform>/).
// Everything is validated before the folder is touched; files.json is written
// last so a failed pack never leaves a manifest claiming success.
func Pack(dir *os.Root, platform string, post Post, m Media, now time.Time) (Manifest, error) {
	if !KnownPlatform(platform) {
		return Manifest{}, fmt.Errorf("platform %q tidak dikenal", platform)
	}
	hasVideo := m.Video != ""
	if platform == "youtube-shorts" {
		if !hasVideo {
			return Manifest{}, sentinel{"paket youtube-shorts butuh video", ErrNeedVideo}
		}
		m.Slides = nil
	}
	if !hasVideo && len(m.Slides) == 0 {
		return Manifest{}, ErrNoMedia
	}
	if len(m.Slides) > maxSlides {
		return Manifest{}, fmt.Errorf("%w: %d slide, maksimal %d", ErrTooManySlides, len(m.Slides), maxSlides)
	}
	if hasVideo && m.VideoSeconds > MaxSeconds(platform) {
		return Manifest{}, sentinel{fmt.Sprintf("video %s detik melebihi batas %s %s detik",
			fmtSec(m.VideoSeconds), platform, fmtSec(MaxSeconds(platform))), ErrTooLong}
	}
	if err := Validate(platform, post); err != nil {
		return Manifest{}, err
	}
	var srt []byte
	if platform == "youtube-shorts" && len(m.Alignment) > 0 {
		var err error
		if srt, err = SRT(m.Alignment); err != nil {
			return Manifest{}, err
		}
	}
	sources := append([]string(nil), m.Slides...)
	if hasVideo {
		sources = append(sources, m.Video)
	}
	for _, s := range sources {
		st, err := os.Stat(s)
		if err != nil {
			return Manifest{}, fmt.Errorf("sumber media tidak bisa dibaca: %w", err)
		}
		if !st.Mode().IsRegular() {
			return Manifest{}, fmt.Errorf("sumber media %s bukan file biasa", s)
		}
	}
	stale, err := listPackage(dir)
	if err != nil {
		return Manifest{}, err
	}

	// Validation done: from here on the folder changes.
	for _, name := range stale {
		if name == postName {
			continue
		}
		if err := dir.Remove(name); err != nil {
			return Manifest{}, fmt.Errorf("hapus %s: %w", name, err)
		}
	}
	if hasVideo {
		if err := copyInto(dir, videoName, m.Video); err != nil {
			return Manifest{}, err
		}
	}
	for i, s := range m.Slides {
		if err := copyInto(dir, fmt.Sprintf("slide-%02d.png", i+1), s); err != nil {
			return Manifest{}, err
		}
	}
	texts := map[string]string{}
	if platform == "youtube-shorts" {
		texts["title.txt"] = post.Title
		texts["description.txt"] = post.Description
		texts["tags.txt"] = strings.Join(post.Tags, ", ")
	} else {
		texts["caption.txt"] = CaptionText(post)
	}
	for name, body := range texts {
		if err := writeFile(dir, name, []byte(body)); err != nil {
			return Manifest{}, err
		}
	}
	if len(srt) > 0 {
		if err := writeFile(dir, "subtitles.srt", srt); err != nil {
			return Manifest{}, err
		}
	}

	names, err := listPackage(dir)
	if err != nil {
		return Manifest{}, err
	}
	man := Manifest{Platform: platform, SRT: len(srt) > 0, PackedAt: now, Files: []FileInfo{}}
	if hasVideo {
		man.Seconds = m.VideoSeconds
	}
	for _, name := range names {
		if name == manifestName {
			continue
		}
		st, err := dir.Lstat(name)
		if err != nil {
			return Manifest{}, err
		}
		man.Files = append(man.Files, FileInfo{Name: name, Bytes: st.Size()})
	}
	body, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	if err := writeFile(dir, manifestName, body); err != nil {
		return Manifest{}, err
	}
	return man, nil
}

// listPackage returns the sorted names in dir, failing on anything that is not
// a regular file.
func listPackage(dir *os.Root) ([]string, error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.Type().IsRegular() {
			return nil, notRegularError{e.Name()}
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

func writeFile(dir *os.Root, name string, data []byte) error {
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("tulis %s: %w", name, err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("tulis %s: %w", name, err)
	}
	return f.Close()
}

func copyInto(dir *os.Root, name, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("buka sumber media: %w", err)
	}
	defer in.Close()
	out, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("tulis %s: %w", name, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("salin %s: %w", name, err)
	}
	return out.Close()
}

func fmtSec(s float64) string { return strconv.FormatFloat(s, 'f', -1, 64) }
