package server

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"openace/internal/export"
	"openace/internal/store"
)

const errNoPackage = "package does not exist yet"

// maxManifestBytes bounds the files.json read for the package list.
const maxManifestBytes = 1 << 20

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/productions/{id}/export", s.listExport)
		mux.HandleFunc("GET /api/productions/{id}/export/{platform}/zip", s.exportZip)
	})
}

type exportPackageJSON struct {
	Platform string            `json:"platform"`
	Manifest *export.Manifest  `json:"manifest"`
	Files    []export.FileInfo `json:"files"`
}

// safeNameRE is the whitelist of package file names: every name pack writes
// matches it.
var safeNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// safePackageName reports whether name is a flat file name that is safe in a
// zip extracted on any system. An agent can create names such as
// `..\..\x.bat`, legal on macOS but a path traversal on Windows.
func safePackageName(name string) bool {
	return safeNameRE.MatchString(name)
}

// packageFile is one regular file of a package folder.
type packageFile struct {
	name string
	size int64
}

// openPackage opens export/<platform>/ of the production folder dir as its
// own root, refusing it when it is not a real folder (a symlink, say). Only
// the regular files directly in it whose name is a safe flat name are
// returned, sorted by name: symlinks, subfolders and other names are skipped. os.ErrNotExist means there is no package folder.
func openPackage(dir, platform string) (*os.Root, []packageFile, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	rel := path.Join("export", platform)
	fi, err := root.Lstat(rel)
	if err != nil {
		return nil, nil, err
	}
	if !fi.IsDir() {
		return nil, nil, os.ErrNotExist
	}
	pkg, err := root.OpenRoot(rel)
	if err != nil {
		return nil, nil, err
	}
	d, err := pkg.Open(".")
	if err != nil {
		pkg.Close()
		return nil, nil, err
	}
	entries, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		pkg.Close()
		return nil, nil, err
	}
	var files []packageFile
	for _, e := range entries {
		if !e.Type().IsRegular() || !safePackageName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, packageFile{e.Name(), info.Size()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	return pkg, files, nil
}

// openRegular opens name in pkg only when it is a regular file, not through
// a symlink.
func openRegular(pkg *os.Root, name string) (*os.File, fs.FileInfo, error) {
	fi, err := pkg.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, os.ErrNotExist
	}
	f, err := pkg.Open(name)
	if err != nil {
		return nil, nil, err
	}
	fi, err = f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, os.ErrNotExist
	}
	return f, fi, nil
}

// readManifest returns the package's files.json, nil when it is absent or
// unreadable.
func readManifest(pkg *os.Root) *export.Manifest {
	f, _, err := openRegular(pkg, "files.json")
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxManifestBytes))
	if err != nil {
		return nil
	}
	var m export.Manifest
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return &m
}

// productionForExport loads the production named by the path, writing a 404 or
// 500 when it cannot.
func (s *Server) productionForExport(w http.ResponseWriter, r *http.Request) (store.Production, bool) {
	p, err := s.cfg.Store.GetProduction(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "production not found")
		return p, false
	}
	if err != nil {
		log.Printf("openace: read production: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the production")
		return p, false
	}
	return p, true
}

// listExport lists the production's export packages (only the platforms
// whose folder exists) and its YouTube uploads, newest first.
func (s *Server) listExport(w http.ResponseWriter, r *http.Request) {
	p, ok := s.productionForExport(w, r)
	if !ok {
		return
	}
	pkgs := []exportPackageJSON{}
	if p.Dir != "" {
		for _, platform := range export.Platforms {
			pkg, files, err := openPackage(p.Dir, platform)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					log.Printf("openace: read package %s: %v", platform, err)
				}
				continue
			}
			out := exportPackageJSON{Platform: platform, Manifest: readManifest(pkg), Files: []export.FileInfo{}}
			pkg.Close()
			for _, f := range files {
				out.Files = append(out.Files, export.FileInfo{Name: f.name, Bytes: f.size})
			}
			pkgs = append(pkgs, out)
		}
	}
	list, err := s.cfg.Store.ListYouTubeUploads(r.Context(), p.ID)
	if err != nil {
		log.Printf("openace: list YouTube uploads: %v", err)
		writeError(w, http.StatusInternalServerError, "could not read the YouTube uploads")
		return
	}
	uploads := make([]ytUploadJSON, 0, len(list))
	for _, u := range list {
		uploads = append(uploads, toYTUploadJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"packages": pkgs, "uploads": uploads})
}

// exportZip streams export/<platform>/ as a zip of its regular files.
func (s *Server) exportZip(w http.ResponseWriter, r *http.Request) {
	platform := r.PathValue("platform")
	if !export.KnownPlatform(platform) {
		writeError(w, http.StatusBadRequest, "unknown platform: "+platform)
		return
	}
	p, ok := s.productionForExport(w, r)
	if !ok {
		return
	}
	if p.Dir == "" {
		writeError(w, http.StatusNotFound, errNoPackage)
		return
	}
	pkg, files, err := openPackage(p.Dir, platform)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("openace: read package %s: %v", platform, err)
		}
		writeError(w, http.StatusNotFound, errNoPackage)
		return
	}
	defer pkg.Close()
	if len(files) == 0 {
		writeError(w, http.StatusNotFound, errNoPackage)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+titleSlug(p.Title)+"-"+platform+`.zip"`)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	for _, pf := range files {
		if err := zipFile(zw, pkg, pf.name); err != nil {
			// The headers are sent: all we can do is cut the archive short.
			log.Printf("openace: zip package %s: %v", platform, err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		log.Printf("openace: zip package %s: %v", platform, err)
	}
}

func zipFile(zw *zip.Writer, pkg *os.Root, name string) error {
	f, fi, err := openRegular(pkg, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil // replaced by something else since the listing: skip it
	}
	if err != nil {
		return err
	}
	defer f.Close()
	method := zip.Deflate
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".png", ".jpg", ".jpeg":
		method = zip.Store // already compressed
	}
	zf, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: fi.ModTime()})
	if err != nil {
		return err
	}
	_, err = io.Copy(zf, f)
	return err
}

// titleSlug is title lowercased with every run of characters outside
// [a-z0-9] turned into one "-", at most 60 characters, or "production".
func titleSlug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	s := b.String()
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-")
	}
	if s == "" {
		return "production"
	}
	return s
}
