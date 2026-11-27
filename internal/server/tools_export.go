package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openace/internal/export"
	"openace/internal/store"
)

func init() {
	agentTools["export-pack"] = (*Server).agentExportPack
}

// Default media of a package, used when the agent names none.
const (
	exportDefaultVideo     = "renders/video.mp4"
	exportDefaultSlides    = "slides/*.png"
	exportDefaultAlignment = "audio/alignment.json"
	// maxAlignmentBytes bounds the alignment.json read into memory.
	maxAlignmentBytes = 8 << 20
	exportPostMax     = 64 << 10
)

type exportRequest struct {
	Platform  string `json:"platform"`
	Video     string `json:"video"`
	Slides    string `json:"slides"`
	Alignment string `json:"alignment"`
}

// exportResult is files.json plus notes for the agent.
type exportResult struct {
	export.Manifest
	Warnings []string `json:"warnings"`
}

// agentExportPack validates export/<platform>/post.json and assembles the
// platform's package from the production's media, then registers every
// package file as an artifact.
func (s *Server) agentExportPack(w http.ResponseWriter, r *http.Request, b agentBody) {
	var in exportRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"invalid JSON"}, nil)
		return
	}
	t, p, err := s.agentToolTask(r.Context(), b, "export", "export-package")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	platform := in.Platform
	if !export.KnownPlatform(platform) {
		s.agentDone(w, badInput{"unknown platform: " + platform}, nil)
		return
	}
	warnings := []string{}
	media, warn, err := exportMedia(p, platform, in)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	warnings = append(warnings, warn...)

	root, post, err := openPackageForPack(p, platform)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	defer root.Close()

	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	if media.Video != "" {
		m := s.cfg.Render
		if m == nil || m.Ready() != nil {
			s.agentDone(w, notReadyErr{}, nil)
			return
		}
		pctx, cancelP := context.WithTimeout(dctx, probeTimeout)
		pr, err := m.Probe(pctx, media.Video)
		cancelP()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				s.agentDone(w, err, nil)
			} else {
				s.agentDone(w, badInput{"the media file could not be read"}, nil)
			}
			return
		}
		if !(pr.Seconds > 0) || math.IsInf(pr.Seconds, 0) {
			s.agentDone(w, badInput{"the media file could not be read"}, nil)
			return
		}
		media.VideoSeconds = pr.Seconds
	}

	if err := s.toolStillCurrent(dctx, t); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	man, err := export.Pack(root, platform, post, media, time.Now().UTC())
	if err != nil {
		s.agentDone(w, packError(err), nil)
		return
	}
	if err := s.toolStillCurrent(dctx, t); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dir := "export/" + platform + "/"
	names := make([]string, 0, len(man.Files)+1)
	for _, f := range man.Files {
		names = append(names, f.Name)
	}
	names = append(names, "files.json")
	for _, name := range names {
		if _, err := s.recordArtifact(dctx, t, dir+name, "export", "tool:export"); err != nil {
			s.agentDone(w, err, nil)
			return
		}
	}
	s.agentDone(w, nil, exportResult{Manifest: man, Warnings: warnings})
}

// packError maps export.Pack's errors the agent can fix to 400.
func packError(err error) error {
	for _, e := range []error{export.ErrInvalidPost, export.ErrTooLong, export.ErrNeedVideo, export.ErrNoMedia,
		export.ErrTooManySlides, export.ErrNotRegular, export.ErrBadAlignment} {
		if errors.Is(err, e) {
			return badInput{err.Error()}
		}
	}
	return err
}

// exportMedia resolves the package's source media inside production p:
// what the agent named, else the defaults that exist.
func exportMedia(p store.Production, platform string, in exportRequest) (export.Media, []string, error) {
	var m export.Media
	var warnings []string
	video := strings.TrimSpace(in.Video)
	if video == "" && defaultExists(p, exportDefaultVideo) {
		video = exportDefaultVideo
	}
	if video != "" {
		abs, err := inputFile(p, video)
		if err != nil {
			return m, nil, err
		}
		m.Video = abs
	}

	slides := strings.TrimSpace(in.Slides)
	if platform == "youtube-shorts" {
		// Shorts take no slides; only say so when there were some.
		if slides != "" {
			warnings = append(warnings, "slides are ignored for youtube-shorts")
		} else if found, _ := globSlides(p, exportDefaultSlides); len(found) > 0 {
			warnings = append(warnings, "slides are ignored for youtube-shorts")
		}
	} else {
		pattern, named := slides, slides != ""
		if !named {
			pattern = exportDefaultSlides
		}
		found, err := globSlides(p, pattern)
		if err != nil {
			return m, nil, err
		}
		if named && len(found) == 0 {
			return m, nil, badInput{"no slides match: " + pattern}
		}
		m.Slides = found
	}

	if platform == "youtube-shorts" {
		align := strings.TrimSpace(in.Alignment)
		if align == "" && defaultExists(p, exportDefaultAlignment) {
			align = exportDefaultAlignment
		}
		if align != "" {
			abs, err := inputFile(p, align)
			if err != nil {
				return m, nil, err
			}
			data, err := readCapped(abs, maxAlignmentBytes)
			if err != nil {
				return m, nil, badInput{"the alignment could not be read: " + align}
			}
			m.Alignment = data
		} else if m.Video != "" {
			warnings = append(warnings, "no alignment, subtitles.srt was not created")
		}
	}
	return m, warnings, nil
}

// defaultExists reports whether a default media path is present at all
// (even as a symlink, which inputFile then judges).
func defaultExists(p store.Production, rel string) bool {
	_, err := os.Lstat(filepath.Join(p.Dir, filepath.FromSlash(rel)))
	return err == nil
}

// globSlides expands pattern inside production p: every match must be a
// regular PNG file in the production. The result is sorted by path. Only the
// pattern is globbed, relative to the production folder, so metacharacters in
// the folder's own path do not count.
func globSlides(p store.Production, pattern string) ([]string, error) {
	// The pattern is checked lexically only: Windows refuses to stat a name
	// holding * or ?. Each match goes through inputFile (SafeJoin) below, which
	// rejects one reached through a symlink out of the production.
	relPattern, err := store.CleanRel(pattern)
	if err != nil {
		return nil, badInput{err.Error()}
	}
	absRoot, err := filepath.Abs(p.Dir)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, err
	}
	matches, err := fs.Glob(os.DirFS(realRoot), filepath.ToSlash(relPattern))
	if err != nil {
		return nil, badInput{"invalid slide pattern: " + pattern}
	}
	if len(matches) == 0 {
		return nil, nil
	}
	type slide struct{ rel, abs string }
	var out []slide
	for _, rel := range matches {
		if !strings.EqualFold(filepath.Ext(rel), ".png") {
			return nil, badInput{"slides must be PNG files: " + rel}
		}
		abs, err := inputFile(p, rel)
		if err != nil {
			return nil, err
		}
		out = append(out, slide{rel, abs})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	paths := make([]string, len(out))
	for i, sl := range out {
		paths[i] = sl.abs
	}
	return paths, nil
}

// openPackageForPack makes sure export/<platform> in production p is a real folder
// (no element a symlink), creating it when missing, and opens it as an
// os.Root. It also reads and validates post.json there.
func openPackageForPack(p store.Production, platform string) (*os.Root, export.Post, error) {
	rel := "export/" + platform
	missing, err := checkPackagePath(p, platform)
	if err != nil {
		return nil, export.Post{}, err
	}
	prod, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, export.Post{}, err
	}
	defer prod.Close()
	if missing {
		if err := prod.MkdirAll(rel, 0o755); err != nil {
			return nil, export.Post{}, badInput{rel + " could not be created"}
		}
		if _, err := checkPackagePath(p, platform); err != nil {
			return nil, export.Post{}, err
		}
	}
	// OpenRoot through the production's root: a symlink swapped in after
	// the check still cannot lead outside the production.
	root, err := prod.OpenRoot(rel)
	if err != nil {
		return nil, export.Post{}, badInput{rel + " is not a regular folder"}
	}
	post, err := readPost(root, rel)
	if err != nil {
		root.Close()
		return nil, export.Post{}, err
	}
	parsed, err := export.ParsePost(platform, post)
	if err != nil {
		root.Close()
		return nil, export.Post{}, badInput{err.Error()}
	}
	return root, parsed, nil
}

// checkPackagePath Lstats export and export/<platform> under p.Dir: each
// must be a directory, not a symlink. missing is true when one is absent.
func checkPackagePath(p store.Production, platform string) (missing bool, err error) {
	for _, rel := range []string{"export", "export/" + platform} {
		fi, err := os.Lstat(filepath.Join(p.Dir, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			return false, badInput{rel + " is not a regular folder (symlinks are not allowed)"}
		}
	}
	return false, nil
}

// readPost reads post.json from the package folder: a regular file of at
// most 64 KiB (ParsePost rejects the one byte over).
func readPost(root *os.Root, rel string) ([]byte, error) {
	name := rel + "/post.json"
	fi, err := root.Lstat("post.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, badInput{"post.json does not exist yet: " + name}
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, badInput{name + " is not a regular file"}
	}
	f, err := root.Open("post.json")
	if err != nil {
		return nil, badInput{"post.json could not be read: " + name}
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, exportPostMax+1))
}

// readCapped reads at most max bytes of file, failing when it is larger.
func readCapped(file string, max int64) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("too large")
	}
	return data, nil
}
