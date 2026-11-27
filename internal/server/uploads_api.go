package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"openace/internal/store"
	"openace/internal/tools/fetch"
)

// Limits of the reference video uploads; vars so tests can shorten them.
var (
	// uploadMaxBytes is the largest video accepted; the request body may be
	// 1 MiB more for the multipart framing.
	uploadMaxBytes int64 = 500 << 20
	// uploadMaxAge is how long an upload not yet used by a production is
	// kept.
	uploadMaxAge = 24 * time.Hour
	// uploadCleanEvery is how often expired uploads are deleted.
	uploadCleanEvery = time.Hour
	// uploadProbeTimeout bounds reading one video's duration.
	uploadProbeTimeout = 30 * time.Second
	// renameFile moves an uploaded video into a production (tests make it
	// fail).
	renameFile = os.Rename
)

const (
	// maxSourceVideos is how many uploaded videos a production may have.
	maxSourceVideos = 3
	// sourceVideoNameMax is the longest <name> of source/lokal-<name>/.
	sourceVideoNameMax = 40

	errNotVideo     = "the file must be an MP4, MOV, or WebM video"
	errVideoTooBig  = "the video is larger than 500 MiB"
	errUploadGone   = "the uploaded video was not found; upload it again"
	errNoUploads    = "video uploads are not available on this server yet"
	errNoFileField  = "the file field is required"
	errVideoDouble  = "duplicate reference video"
	uploadMetaName  = "upload.json"
	uploadPartName  = "video.part"
	uploadVideoName = "video."
)

// tokenRe is an upload token: 16 random bytes in lowercase hex.
var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// videoExts are the accepted upload extensions, lowercase without the dot.
var videoExts = map[string]bool{"mp4": true, "mov": true, "webm": true}

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/uploads/source-video", s.uploadSourceVideo)
	})
}

// uploadMeta is upload.json beside an uploaded video. FileName is the name
// the browser sent, kept only here and never used as a path.
type uploadMeta struct {
	FileName   string `json:"fileName"`
	Size       int64  `json:"size"`
	Ext        string `json:"ext"`
	UploadedAt string `json:"uploadedAt"`
	SHA256     string `json:"sha256"`
}

type uploadJSON struct {
	Token    string `json:"token"`
	FileName string `json:"fileName"`
	Size     int64  `json:"size"`
}

// uploadSourceVideo stores one reference video (multipart field "file") in
// <uploads>/<token>/ until a production takes it.
func (s *Server) uploadSourceVideo(w http.ResponseWriter, r *http.Request) {
	root := s.cfg.UploadsRoot
	if root == "" {
		writeError(w, http.StatusServiceUnavailable, errNoUploads)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, uploadMaxBytes+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "the body must be multipart with a file field")
		return
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, errNoFileField)
			return
		}
		if err != nil {
			uploadFail(w, readErr(err))
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		res, err := saveUpload(root, part)
		part.Close()
		if err != nil {
			uploadFail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}
}

func uploadFail(w http.ResponseWriter, err error) {
	var bad badInput
	var big tooLarge
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &big):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// readErr maps an error reading the request body: past the limit is 413,
// anything else (a cut-off upload, broken multipart) the request's.
func readErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return tooLarge{errVideoTooBig}
	}
	return badInput{"the upload could not be read: " + err.Error()}
}

// partFileName is the file name of part as sent, unchanged (Part.FileName
// would cut it to its last element).
func partFileName(part *multipart.Part) string {
	if _, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition")); err == nil {
		return params["filename"]
	}
	return part.FileName()
}

// baseName is the last element of a client-side path, / or \ separated.
func baseName(name string) string { return name[strings.LastIndexAny(name, `/\`)+1:] }

// videoExt is name's extension, lowercase without the dot.
func videoExt(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(baseName(name)), "."))
}

// saveUpload writes part into a new token folder: video.part first, then,
// once its content is a video matching the extension, video.<ext> and
// upload.json. Any failure deletes the folder.
func saveUpload(root string, part *multipart.Part) (uploadJSON, error) {
	name := partFileName(part)
	ext := videoExt(name)
	if !videoExts[ext] {
		return uploadJSON{}, badInput{errNotVideo}
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return uploadJSON{}, err
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return uploadJSON{}, err
	}
	token := hex.EncodeToString(b[:])
	dir := filepath.Join(root, token)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return uploadJSON{}, err
	}
	kept := false
	defer func() {
		if !kept {
			os.RemoveAll(dir)
		}
	}()
	partPath := filepath.Join(dir, uploadPartName)
	f, err := os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return uploadJSON{}, err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(part, uploadMaxBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return uploadJSON{}, tooLarge{errVideoTooBig}
		}
		return uploadJSON{}, badInput{"the upload could not be read: " + err.Error()}
	}
	if n > uploadMaxBytes {
		return uploadJSON{}, tooLarge{errVideoTooBig}
	}
	if !magicMatches(partPath, ext) {
		return uploadJSON{}, badInput{errNotVideo}
	}
	if err := os.Rename(partPath, filepath.Join(dir, uploadVideoName+ext)); err != nil {
		return uploadJSON{}, err
	}
	meta, err := json.Marshal(uploadMeta{FileName: name, Size: n, Ext: ext, UploadedAt: time.Now().UTC().Format(time.RFC3339), SHA256: hex.EncodeToString(sum.Sum(nil))})
	if err != nil {
		return uploadJSON{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, uploadMetaName), append(meta, '\n'), 0o600); err != nil {
		return uploadJSON{}, err
	}
	kept = true
	return uploadJSON{Token: token, FileName: name, Size: n}, nil
}

// magicMatches reports whether the file at p starts like a video of ext:
// "ftyp" at bytes 4–7 for MP4 and MOV, the EBML header for WebM.
func magicMatches(p, ext string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 8)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	switch ext {
	case "mp4", "mov":
		return string(head[4:8]) == "ftyp"
	case "webm":
		return bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3})
	}
	return false
}

// sourceVideoName is <name> of source/lokal-<name>/ from an uploaded
// file's name: its last element without the extension, lowercase, every run
// of characters outside [a-z0-9] one "-", no "-" at either end, at most
// sourceVideoNameMax characters; "video" when nothing is left.
func sourceVideoName(fileName string) string {
	base := baseName(fileName)
	base = strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	var b strings.Builder
	dash := false
	for _, r := range base {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) > sourceVideoNameMax {
		name = strings.TrimRight(name[:sourceVideoNameMax], "-")
	}
	if name == "" {
		return "video"
	}
	return name
}

// cleanSourceVideoTokens trims a production's upload tokens and drops empty
// ones: none repeated, at most max.
func cleanSourceVideoTokens(in []string, max int) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if seen[tok] {
			return nil, badInput{errVideoDouble}
		}
		seen[tok] = true
		out = append(out, tok)
	}
	if len(out) > max {
		return nil, badInput{fmt.Sprintf("at most %d reference videos", max)}
	}
	return out, nil
}

// pendingVideo is an upload a new production takes.
type pendingVideo struct {
	token string
	dir   string // the token folder
	file  string // the video in it
	meta  uploadMeta
	// rel is where the video goes in the production; duration its length
	// in seconds (0 when unknown).
	rel      string
	duration float64
}

// loadUploads checks every token: an upload not yet taken and not
// expired, whose video is still there.
func (s *Server) loadUploads(tokens []string) ([]pendingVideo, error) {
	out := make([]pendingVideo, 0, len(tokens))
	for _, tok := range tokens {
		v, err := s.loadUpload(tok, time.Now())
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) loadUpload(token string, now time.Time) (pendingVideo, error) {
	root := s.cfg.UploadsRoot
	if root == "" || !tokenRe.MatchString(token) {
		return pendingVideo{}, badInput{errUploadGone}
	}
	dir := filepath.Join(root, token)
	b, err := os.ReadFile(filepath.Join(dir, uploadMetaName))
	if err != nil {
		return pendingVideo{}, badInput{errUploadGone}
	}
	var m uploadMeta
	if json.Unmarshal(b, &m) != nil || !videoExts[m.Ext] {
		return pendingVideo{}, badInput{errUploadGone}
	}
	at, err := time.Parse(time.RFC3339, m.UploadedAt)
	if err != nil || now.Sub(at) > uploadMaxAge {
		return pendingVideo{}, badInput{errUploadGone}
	}
	file := filepath.Join(dir, uploadVideoName+m.Ext)
	if fi, err := os.Lstat(file); err != nil || !fi.Mode().IsRegular() {
		return pendingVideo{}, badInput{errUploadGone}
	}
	return pendingVideo{token: token, dir: dir, file: file, meta: m}, nil
}

// planSourceVideos names each video's folder (source/lokal-<name>/, with
// -2, -3… for repeated names) and reads its duration with ffprobe when
// there is one.
func (s *Server) planSourceVideos(ctx context.Context, vids []pendingVideo) []string {
	ffDir := ""
	if s.cfg.Fetch != nil {
		ffDir, _ = s.cfg.Fetch.FFmpegDir()
	}
	used := map[string]bool{}
	rels := make([]string, 0, len(vids))
	for i := range vids {
		base := "lokal-" + sourceVideoName(vids[i].meta.FileName)
		folder := base
		for n := 2; used[folder]; n++ {
			folder = fmt.Sprintf("%s-%d", base, n)
		}
		used[folder] = true
		vids[i].rel = "source/" + folder + "/" + uploadVideoName + vids[i].meta.Ext
		rels = append(rels, vids[i].rel)
		if ffDir != "" {
			pctx, cancel := context.WithTimeout(ctx, uploadProbeTimeout)
			d, err := fetch.Probe(pctx, ffDir, vids[i].file)
			cancel()
			if err != nil {
				log.Printf("openace: duration of uploaded video %s: %v", vids[i].token, err)
			} else {
				vids[i].duration = d
			}
		}
	}
	return rels
}

// sourceVideoMeta is meta.json beside a placed upload.
type sourceVideoMeta struct {
	Origin     string  `json:"origin"`
	FileName   string  `json:"fileName"`
	Size       int64   `json:"size"`
	Duration   float64 `json:"duration"`
	UploadedAt string  `json:"uploadedAt"`
	SHA256     string  `json:"sha256"`
}

// placeSourceVideos moves each video into new production p (through an
// os.Root on its folder), writes its meta.json and registers both as
// artifacts with origin upload. On failure it moves back what it moved, so
// the tokens stay usable; undo does the same for a later failure.
func (s *Server) placeSourceVideos(ctx context.Context, p store.Production, vids []pendingVideo) (undo func(), err error) {
	type movedVideo struct{ from, to string }
	var moved []movedVideo
	undo = func() {
		for i := len(moved) - 1; i >= 0; i-- {
			if err := renameFile(moved[i].to, moved[i].from); err != nil {
				log.Printf("openace: restore uploaded video %s: %v", moved[i].from, err)
			}
		}
		moved = nil
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fail := func(err error) (func(), error) {
		undo()
		return nil, err
	}
	for _, v := range vids {
		if err := root.MkdirAll(filepath.Dir(v.rel), 0o755); err != nil {
			return fail(err)
		}
		dst, err := store.SafeJoin(p.Dir, v.rel)
		if err != nil {
			return fail(err)
		}
		if _, err := root.Lstat(v.rel); err == nil {
			return fail(fmt.Errorf("%s already exists", v.rel))
		}
		switch err := renameFile(v.file, dst); {
		case err == nil:
			moved = append(moved, movedVideo{v.file, dst})
		case errors.Is(err, syscall.EXDEV):
			// Uploads on another file system: copy; the token folder still
			// holds the original until it is deleted.
			if err := copyIntoRoot(root, v.file, v.rel); err != nil {
				return fail(err)
			}
		case errors.Is(err, os.ErrNotExist):
			return fail(badInput{errUploadGone})
		default:
			return fail(err)
		}
		meta, err := json.MarshalIndent(sourceVideoMeta{Origin: "upload", FileName: v.meta.FileName, Size: v.meta.Size,
			Duration: v.duration, UploadedAt: v.meta.UploadedAt, SHA256: v.meta.SHA256}, "", "  ")
		if err != nil {
			return fail(err)
		}
		if err := root.WriteFile(filepath.Join(filepath.Dir(v.rel), "meta.json"), append(meta, '\n'), 0o644); err != nil {
			return fail(err)
		}
	}
	for _, v := range vids {
		for _, a := range []store.Artifact{
			{ProductionID: p.ID, Path: v.rel, Kind: "video", Origin: "upload"},
			{ProductionID: p.ID, Path: filepath.ToSlash(filepath.Join(filepath.Dir(v.rel), "meta.json")), Kind: "meta", Origin: "upload"},
		} {
			if _, err := s.cfg.Store.PutArtifact(ctx, a); err != nil {
				return fail(err)
			}
		}
	}
	return undo, nil
}

// copyIntoRoot copies the file at from to rel inside root, which must not
// exist yet.
func copyIntoRoot(root *os.Root, from, rel string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		root.Remove(rel)
		return err
	}
	return dst.Close()
}

// dropUploads deletes the token folders of videos now in a production.
func dropUploads(vids []pendingVideo) {
	for _, v := range vids {
		if err := os.RemoveAll(v.dir); err != nil {
			log.Printf("openace: delete upload %s: %v", v.token, err)
		}
	}
}

// cleanUploads deletes the uploads older than uploadMaxAge at now.
func (s *Server) cleanUploads(now time.Time) {
	root := s.cfg.UploadsRoot
	if root == "" {
		return
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if uploadExpired(dir, now) {
			if err := os.RemoveAll(dir); err != nil {
				log.Printf("openace: delete expired upload %s: %v", e.Name(), err)
			}
		}
	}
}

// uploadExpired reports whether the upload in dir is older than
// uploadMaxAge: by upload.json's uploadedAt, or, for an upload cut off
// before it was written, by the newest modification time in dir.
func uploadExpired(dir string, now time.Time) bool {
	if b, err := os.ReadFile(filepath.Join(dir, uploadMetaName)); err == nil {
		var m uploadMeta
		if json.Unmarshal(b, &m) == nil {
			if at, err := time.Parse(time.RFC3339, m.UploadedAt); err == nil {
				return now.Sub(at) > uploadMaxAge
			}
		}
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return false
	}
	newest := fi.ModTime()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if info, err := e.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return now.Sub(newest) > uploadMaxAge
}

// uploadJanitor deletes expired uploads every uploadCleanEvery until the
// server closes.
func (s *Server) uploadJanitor() {
	defer close(s.janitorDone)
	t := time.NewTicker(uploadCleanEvery)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-t.C:
			s.cleanUploads(now)
		}
	}
}
