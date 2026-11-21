package server

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"openace/internal/store"
)

// fileTypes are the Content-Types of the files productions hold, before
// the system's table is asked. HTML is served as plain text: a production
// file is never run as a page of this origin.
var fileTypes = map[string]string{
	".md":   "text/markdown",
	".txt":  "text/plain",
	".json": "application/json",
	".srt":  "text/plain",
	".vtt":  "text/vtt",
	".csv":  "text/csv",
	".yaml": "text/yaml",
	".yml":  "text/yaml",
	".html": "text/plain",
	".htm":  "text/plain",
	".svg":  "image/svg+xml",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".m4a":  "audio/mp4",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mov":  "video/quicktime",
}

// contentType is the Content-Type of a file named name; text types say
// they are UTF-8.
func contentType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	ct, ok := fileTypes[ext]
	if !ok {
		ct = mime.TypeByExtension(ext)
	}
	if ct == "" {
		return "application/octet-stream"
	}
	if strings.Contains(ct, "charset=") {
		return ct
	}
	if strings.HasPrefix(ct, "text/") || ct == "application/json" {
		return ct + "; charset=utf-8"
	}
	return ct
}

// productionFile serves a regular file inside a production's folder. Paths
// leaving the folder (.., absolute, symlinks pointing out), folders and
// missing files are all 404.
func (s *Server) productionFile(w http.ResponseWriter, r *http.Request) {
	notFound := func() { writeError(w, http.StatusNotFound, "file tidak ditemukan") }
	p, err := s.cfg.Store.GetProduction(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Dir == "") {
		notFound()
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	abs, err := store.SafeJoin(p.Dir, filepath.FromSlash(r.PathValue("path")))
	if err != nil {
		notFound()
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		notFound()
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		notFound()
		return
	}
	fileHeaders(w.Header(), abs)
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// fileHeaders sets the headers of a served file named name: its type, and
// the ones that keep it from ever running as a page of this origin.
func fileHeaders(h http.Header, name string) {
	h.Set("Content-Type", contentType(name))
	h.Set("X-Content-Type-Options", "nosniff")
	// Agents write these files: never let one run script as this origin
	// (an SVG opened directly, say).
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	h.Set("Cache-Control", "no-cache")
}
