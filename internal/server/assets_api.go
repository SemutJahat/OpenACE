package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openace/internal/assets"
	"openace/internal/store"
)

const (
	// maxAssetRequest bounds one upload request, all its files together.
	maxAssetRequest = 100 << 20
	// assetFormMemory is how much of a multipart form stays in memory.
	assetFormMemory = 8 << 20
)

// assetKinds are the kinds an asset may have.
var assetKinds = []string{"character", "location", "object", "style", "logo", "audio", "voice"}

// assetMu serializes writing asset versions and copying them into
// productions, so version numbers and folders stay in step. Nothing under
// it calls the pipeline.
var assetMu sync.Mutex

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/assets", s.listAssets)
		mux.HandleFunc("POST /api/assets", s.createAsset)
		mux.HandleFunc("GET /api/assets/{id}", s.getAsset)
		mux.HandleFunc("PUT /api/assets/{id}", s.updateAsset)
		mux.HandleFunc("DELETE /api/assets/{id}", s.deleteAsset)
		mux.HandleFunc("POST /api/assets/{id}/activate", s.assetStatus("active"))
		mux.HandleFunc("POST /api/assets/{id}/archive", s.assetStatus("archived"))
		mux.HandleFunc("GET /api/assets/{id}/v/{version}/files/{name}", s.assetFile)
		mux.HandleFunc("DELETE /api/productions/{id}/draft-assets", s.deleteDraftAssets)
		mux.HandleFunc("POST /api/productions/{id}/artifacts/save-asset", s.saveArtifactAsset)
	})
	lockAssets = lockProductionAssets
}

// tooLarge is a file or request over its limit: 413.
type tooLarge struct{ msg string }

func (e tooLarge) Error() string { return e.msg }

// assetStore is the asset folder, nil while Config.AssetsRoot is unset.
func (s *Server) assetStore() *assets.Store {
	if s.cfg.AssetsRoot == "" {
		return nil
	}
	return &assets.Store{Root: s.cfg.AssetsRoot}
}

// assetsOr503 is the asset folder, or answers 503 and returns nil.
func (s *Server) assetsOr503(w http.ResponseWriter) *assets.Store {
	st := s.assetStore()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "asset library is not enabled")
	}
	return st
}

// assetFail answers err for an asset route.
func assetFail(w http.ResponseWriter, err error) {
	var bad badInput
	var big tooLarge
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &big):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "asset not found")
	case errors.Is(err, store.ErrAssetStale):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

type assetJSON struct {
	ID                 string    `json:"id"`
	Kind               string    `json:"kind"`
	Name               string    `json:"name"`
	Description        string    `json:"description"`
	Status             string    `json:"status"`
	Origin             string    `json:"origin"`
	SourceProductionID string    `json:"sourceProductionId"`
	SourceURL          string    `json:"sourceUrl"`
	Tags               []string  `json:"tags"`
	Version            int       `json:"version"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func toAssetJSON(a store.Asset) assetJSON {
	if a.Tags == nil {
		a.Tags = []string{}
	}
	return assetJSON{a.ID, a.Kind, a.Name, a.Description, a.Status, a.Origin, a.SourceProductionID, a.SourceURL, a.Tags, a.Version, a.CreatedAt, a.UpdatedAt}
}

type versionJSON struct {
	Version   int               `json:"version"`
	Files     []string          `json:"files"`
	Meta      map[string]string `json:"meta"`
	CreatedAt time.Time         `json:"createdAt"`
}

func toVersionJSON(v store.AssetVersion) versionJSON {
	if v.Files == nil {
		v.Files = []string{}
	}
	if v.Meta == nil {
		v.Meta = map[string]string{}
	}
	return versionJSON{v.Version, v.Files, v.Meta, v.CreatedAt}
}

// tagList is tags in a JSON body: an array, or one comma separated string.
type tagList []string

func (t *tagList) UnmarshalJSON(b []byte) error {
	var arr []string
	if json.Unmarshal(b, &arr) == nil {
		*t = parseTags(arr...)
		return nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err != nil {
		return errors.New("tags must be an array or text")
	}
	*t = parseTags(one)
	return nil
}

// parseTags splits comma separated tags, trims them and drops empty ones
// and repeats (ignoring case).
func parseTags(in ...string) []string {
	out := []string{}
	for _, chunk := range in {
		for _, t := range strings.Split(chunk, ",") {
			t = strings.TrimSpace(t)
			if t == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, t) }) {
				continue
			}
			out = append(out, t)
		}
	}
	return out
}

func validKind(kind string) error {
	if !slices.Contains(assetKinds, kind) {
		return badInput{"unknown asset kind: " + kind + " (choose: " + strings.Join(assetKinds, ", ") + ")"}
	}
	return nil
}

// metaOf is the metadata a version records.
func metaOf(a store.Asset) map[string]string {
	return map[string]string{"kind": a.Kind, "name": a.Name, "description": a.Description, "tags": strings.Join(a.Tags, ",")}
}

// openMedia checks that f is an image or audio by its first bytes and
// rewinds it.
func openMedia(f io.ReadSeeker, name string) error {
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return err
	}
	if !assets.IsMedia(head[:n]) {
		return badInput{"not a supported image or audio file: " + name}
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

// uploadFiles checks the files of an upload and returns them as readers
// by name, with the function that closes them. The files must be plain
// names, none repeated, each at most 25 MiB and an image or audio.
func uploadFiles(fhs []*multipart.FileHeader) (map[string]io.Reader, func(), error) {
	files := map[string]io.Reader{}
	var opened []io.Closer
	closeAll := func() {
		for _, c := range opened {
			c.Close()
		}
	}
	for _, fh := range fhs {
		if err := assets.CheckName(fh.Filename); err != nil {
			closeAll()
			return nil, nil, badInput{err.Error()}
		}
		if _, dup := files[fh.Filename]; dup {
			closeAll()
			return nil, nil, badInput{"duplicate file name: " + fh.Filename}
		}
		if fh.Size > assets.MaxFileSize {
			closeAll()
			return nil, nil, tooLarge{"file larger than 25 MiB: " + fh.Filename}
		}
		f, err := fh.Open()
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		opened = append(opened, f)
		if err := openMedia(f, fh.Filename); err != nil {
			closeAll()
			return nil, nil, err
		}
		files[fh.Filename] = f
	}
	return files, closeAll, nil
}

// parseAssetForm reads a multipart request, answering 4xx itself.
func parseAssetForm(w http.ResponseWriter, r *http.Request) (*multipart.Form, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAssetRequest)
	if err := r.ParseMultipartForm(assetFormMemory); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			writeError(w, http.StatusRequestEntityTooLarge, "upload is too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid multipart form")
		}
		return nil, false
	}
	return r.MultipartForm, true
}

func formValue(f *multipart.Form, key string) (string, bool) {
	v, ok := f.Value[key]
	if !ok || len(v) == 0 {
		return "", false
	}
	return strings.TrimSpace(v[0]), true
}

// createAssetFiles stores a as version 1 holding files, its metadata plus
// extra in the version's meta: the folder first, then the row; a failure
// leaves neither.
func (s *Server) createAssetFiles(ctx context.Context, st *assets.Store, a store.Asset, files map[string]io.Reader, extra map[string]string) (store.Asset, error) {
	assetMu.Lock()
	defer assetMu.Unlock()
	a.ID = store.NewID()
	names, err := st.WriteVersion(a.ID, 1, files)
	if err != nil {
		_ = st.RemoveAll(a.ID)
		return store.Asset{}, err
	}
	meta := metaOf(a)
	maps.Copy(meta, extra)
	made, err := s.cfg.Store.CreateAsset(ctx, a, names, meta)
	if err != nil {
		_ = st.RemoveAll(a.ID)
		return store.Asset{}, err
	}
	// The row is committed: its files stay, whatever asset.json does.
	if err := st.WriteMeta(made.ID, assetMetaFile(made, names)); err != nil {
		log.Printf("asset %s: asset.json not written: %v", made.ID, err)
	}
	return made, nil
}

// assetMetaFile is the content of <id>/asset.json.
func assetMetaFile(a store.Asset, files []string) map[string]any {
	return map[string]any{"id": a.ID, "version": a.Version, "kind": a.Kind, "name": a.Name, "description": a.Description,
		"tags": a.Tags, "status": a.Status, "origin": a.Origin, "files": files}
}

func (s *Server) listAssets(w http.ResponseWriter, r *http.Request) {
	if s.assetsOr503(w) == nil {
		return
	}
	q := r.URL.Query()
	list, err := s.cfg.Store.ListAssets(r.Context(), store.AssetFilter{Kind: q.Get("kind"), Status: q.Get("status"), Tag: q.Get("tag"), Query: q.Get("q")})
	if err != nil {
		assetFail(w, err)
		return
	}
	out := make([]assetJSON, 0, len(list))
	for _, a := range list {
		out = append(out, toAssetJSON(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getAsset(w http.ResponseWriter, r *http.Request) {
	if s.assetsOr503(w) == nil {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	a, err := s.cfg.Store.GetAsset(ctx, id)
	if err != nil {
		assetFail(w, err)
		return
	}
	vs, err := s.cfg.Store.ListAssetVersions(ctx, id)
	if err == nil {
		var uses []store.AssetUse
		if uses, err = s.cfg.Store.ListAssetUses(ctx, id); err == nil {
			type use struct {
				ID      string `json:"id"`
				Title   string `json:"title"`
				Version int    `json:"version"`
			}
			versions := make([]versionJSON, 0, len(vs))
			for _, v := range vs {
				versions = append(versions, toVersionJSON(v))
			}
			prods := make([]use, 0, len(uses))
			for _, u := range uses {
				prods = append(prods, use{u.ProductionID, u.Title, u.Version})
			}
			writeJSON(w, http.StatusOK, map[string]any{"asset": toAssetJSON(a), "versions": versions, "productions": prods})
			return
		}
	}
	assetFail(w, err)
}

// createAsset: multipart kind, name, description, tags and files.
func (s *Server) createAsset(w http.ResponseWriter, r *http.Request) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	form, ok := parseAssetForm(w, r)
	if !ok {
		return
	}
	defer form.RemoveAll()
	kind, _ := formValue(form, "kind")
	name, _ := formValue(form, "name")
	desc, _ := formValue(form, "description")
	tags, _ := formValue(form, "tags")
	if err := validKind(kind); err != nil {
		assetFail(w, err)
		return
	}
	if name == "" {
		assetFail(w, badInput{"asset name is required"})
		return
	}
	if len(form.File["files"]) == 0 {
		assetFail(w, badInput{"at least one file is required"})
		return
	}
	files, closeAll, err := uploadFiles(form.File["files"])
	if err != nil {
		assetFail(w, err)
		return
	}
	defer closeAll()
	a, err := s.createAssetFiles(r.Context(), st, store.Asset{Kind: kind, Name: name, Description: desc, Tags: parseTags(tags),
		Status: "active", Origin: "upload"}, files, nil)
	if err != nil {
		assetFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAssetJSON(a))
}

// updateAsset makes a new version with the metadata sent (what is absent
// stays). Files sent replace the file set; without any, the new version
// holds the previous version's files, copied.
func (s *Server) updateAsset(w http.ResponseWriter, r *http.Request) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	id := r.PathValue("id")
	if _, err := s.cfg.Store.GetAsset(r.Context(), id); err != nil {
		assetFail(w, err)
		return
	}
	form, ok := parseAssetForm(w, r)
	if !ok {
		return
	}
	defer form.RemoveAll()
	var files map[string]io.Reader
	if len(form.File["files"]) > 0 {
		var closeAll func()
		var err error
		if files, closeAll, err = uploadFiles(form.File["files"]); err != nil {
			assetFail(w, err)
			return
		}
		defer closeAll()
	}

	assetMu.Lock()
	defer assetMu.Unlock()
	ctx := r.Context()
	cur, err := s.cfg.Store.GetAsset(ctx, id)
	if err != nil {
		assetFail(w, err)
		return
	}
	m := cur
	if v, ok := formValue(form, "kind"); ok {
		if err := validKind(v); err != nil {
			assetFail(w, err)
			return
		}
		m.Kind = v
	}
	if v, ok := formValue(form, "name"); ok {
		if v == "" {
			assetFail(w, badInput{"asset name is required"})
			return
		}
		m.Name = v
	}
	if v, ok := formValue(form, "description"); ok {
		m.Description = v
	}
	if v, ok := formValue(form, "tags"); ok {
		m.Tags = parseTags(v)
	}
	next := cur.Version + 1
	var names []string
	if files != nil {
		names, err = st.WriteVersion(id, next, files)
	} else if err = os.MkdirAll(filepath.Dir(st.Dir(id, next)), 0o755); err == nil {
		// Exclusive, like WriteVersion: an orphan folder is never reused.
		if err = os.Mkdir(st.Dir(id, next), 0o755); err == nil {
			if err = st.CopyInto(id, cur.Version, st.Dir(id, next)); err == nil {
				names, err = st.Files(id, next)
			}
		}
	}
	if err != nil {
		_ = st.RemoveVersion(id, next)
		assetFail(w, err)
		return
	}
	updated, err := s.cfg.Store.UpdateAssetMeta(ctx, id, cur.Version, m, names, metaOf(m))
	if err != nil {
		_ = st.RemoveVersion(id, next)
		assetFail(w, err)
		return
	}
	// The row is committed: its files stay, whatever asset.json does.
	if err := st.WriteMeta(id, assetMetaFile(updated, names)); err != nil {
		log.Printf("asset %s: asset.json not written: %v", id, err)
	}
	writeJSON(w, http.StatusOK, toAssetJSON(updated))
}

// assetStatus sets the status of the asset in the route.
func (s *Server) assetStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.assetsOr503(w) == nil {
			return
		}
		id := r.PathValue("id")
		if err := s.cfg.Store.SetAssetStatus(r.Context(), id, status); err != nil {
			assetFail(w, err)
			return
		}
		a, err := s.cfg.Store.GetAsset(r.Context(), id)
		if err != nil {
			assetFail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toAssetJSON(a))
	}
}

// assetFile serves one file of one version of an asset.
func (s *Server) assetFile(w http.ResponseWriter, r *http.Request) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	notFound := func() { writeError(w, http.StatusNotFound, "file not found") }
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || version < 1 {
		notFound()
		return
	}
	f, err := st.Open(r.PathValue("id"), version, r.PathValue("name"))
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
	fileHeaders(w.Header(), f.Name())
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// deleteAsset removes an asset, its versions, locks and library folder.
// Copies already in production folders stay.
func (s *Server) deleteAsset(w http.ResponseWriter, r *http.Request) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	id := r.PathValue("id")
	assetMu.Lock()
	defer assetMu.Unlock()
	if err := s.cfg.Store.DeleteAsset(r.Context(), id); err != nil {
		assetFail(w, err)
		return
	}
	if err := st.RemoveAll(id); err != nil {
		log.Printf("asset %s: folder not removed: %v", id, err)
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteDraftAssets removes the drafts a production's roles saved, folders
// and rows.
func (s *Server) deleteDraftAssets(w http.ResponseWriter, r *http.Request) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	ctx := r.Context()
	p, err := s.cfg.Store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "production not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	assetMu.Lock()
	defer assetMu.Unlock()
	ids, err := s.cfg.Store.DeleteDraftsOf(ctx, p.ID)
	if err != nil {
		assetFail(w, err)
		return
	}
	for _, id := range ids {
		_ = st.RemoveAll(id)
	}
	n := len(ids)
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}

// assetFromProduction stores the files at rels in production p (relative
// paths, images or audio, none over 25 MiB) as version 1 of a new asset
// shaped like base.
func (s *Server) assetFromProduction(ctx context.Context, st *assets.Store, p store.Production, base store.Asset, rels []string) (store.Asset, error) {
	if err := validKind(base.Kind); err != nil {
		return store.Asset{}, err
	}
	if strings.TrimSpace(base.Name) == "" {
		return store.Asset{}, badInput{"asset name is required"}
	}
	if len(rels) == 0 {
		return store.Asset{}, badInput{"at least one file is required"}
	}
	files := map[string]io.Reader{}
	var opened []*os.File
	defer func() {
		for _, f := range opened {
			f.Close()
		}
	}()
	for _, rel := range rels {
		abs, err := inputFile(p, rel)
		if err != nil {
			return store.Asset{}, err
		}
		name := filepath.Base(abs)
		if err := assets.CheckName(name); err != nil {
			return store.Asset{}, badInput{err.Error()}
		}
		if _, dup := files[name]; dup {
			return store.Asset{}, badInput{"duplicate file name: " + name}
		}
		f, err := os.Open(abs)
		if err != nil {
			return store.Asset{}, badInput{errFileAbsent + ": " + rel}
		}
		opened = append(opened, f)
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			return store.Asset{}, badInput{errFileAbsent + ": " + rel}
		}
		if fi.Size() > assets.MaxFileSize {
			return store.Asset{}, badInput{"file larger than 25 MiB: " + rel}
		}
		if err := openMedia(f, rel); err != nil {
			return store.Asset{}, err
		}
		files[name] = f
	}
	// A file whose latest artifact came from a fetched link makes the
	// asset external, with that link; the rest stay the role's.
	base.Origin, base.SourceProductionID = "role", p.ID
	var extra map[string]string
	for _, rel := range rels {
		src, err := s.cfg.Store.LatestArtifactSource(ctx, p.ID, filepath.ToSlash(filepath.Clean(rel)))
		if err != nil {
			return store.Asset{}, err
		}
		if src.URL != "" {
			base.Origin, base.SourceURL = "external", src.URL
			extra = map[string]string{"creator": src.Creator, "fetchedAt": src.FetchedAt}
			break
		}
	}
	return s.createAssetFiles(ctx, st, base, files, extra)
}

// saveArtifactAsset turns a file of a production into an active asset.
func (s *Server) saveArtifactAsset(w http.ResponseWriter, r *http.Request) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	var req struct {
		Path        string  `json:"path"`
		Kind        string  `json:"kind"`
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Tags        tagList `json:"tags"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	p, err := s.cfg.Store.GetProduction(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "production not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p.Dir == "" {
		assetFail(w, badInput{"the production folder does not exist yet"})
		return
	}
	tags := []string(req.Tags)
	if tags == nil {
		tags = []string{}
	}
	a, err := s.assetFromProduction(r.Context(), st, p, store.Asset{Kind: req.Kind, Name: strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description), Tags: tags, Status: "active"}, []string{req.Path})
	if err != nil {
		assetFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAssetJSON(a))
}

// useAsset copies version of asset id (0: the latest) into production p's
// folder, assets/<id>/v<n>, unless that folder is there, and locks the
// version for p. It returns the folder relative to p. The asset must be
// active.
func (s *Server) useAsset(ctx context.Context, p store.Production, id string, version int) (string, error) {
	st := s.assetStore()
	if st == nil {
		return "", badInput{"asset library is not enabled"}
	}
	if p.Dir == "" {
		return "", badInput{"the production folder does not exist yet"}
	}
	assetMu.Lock()
	defer assetMu.Unlock()
	a, err := s.activeAsset(ctx, id)
	if err != nil {
		return "", err
	}
	if version == 0 {
		// A production keeps the version it locked; only an explicit
		// version moves the lock.
		version = a.Version
		locks, err := s.cfg.Store.ListProductionAssets(ctx, p.ID)
		if err != nil {
			return "", err
		}
		for _, l := range locks {
			if l.AssetID == id {
				version = l.Version
			}
		}
	}
	if _, err := s.cfg.Store.GetAssetVersion(ctx, id, version); errors.Is(err, store.ErrNotFound) {
		return "", badInput{"asset version not found: " + id + " v" + strconv.Itoa(version)}
	} else if err != nil {
		return "", err
	}
	rel := "assets/" + id + "/v" + strconv.Itoa(version)
	abs, err := store.SafeJoin(p.Dir, filepath.FromSlash(rel))
	if err != nil {
		return "", badInput{err.Error()}
	}
	if fi, err := os.Lstat(abs); os.IsNotExist(err) {
		if err := os.MkdirAll(abs, 0o755); err != nil {
			return "", err
		}
		// The folder may have been made through a link planted meanwhile.
		if again, err := store.SafeJoin(p.Dir, filepath.FromSlash(rel)); err != nil || again != abs {
			return "", badInput{"path leaves the production folder"}
		}
		if err := st.CopyInto(id, version, abs); err != nil {
			_ = os.RemoveAll(abs)
			return "", err
		}
	} else if err != nil {
		return "", err
	} else if !fi.IsDir() {
		return "", badInput{"assets/" + id + " in the production folder is not a folder"}
	}
	if err := s.cfg.Store.LockProductionAsset(ctx, p.ID, id, version); err != nil {
		return "", err
	}
	return rel, nil
}

// activeAsset is asset id, which must exist and be active; otherwise a
// badInput the agent can read.
func (s *Server) activeAsset(ctx context.Context, id string) (store.Asset, error) {
	a, err := s.cfg.Store.GetAsset(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && a.Status != "active") {
		return store.Asset{}, badInput{"asset not found or not active: " + id}
	}
	return a, err
}

// lockProductionAssets is the lockAssets hook: it checks that every asset
// in ids is active, then copies the latest version of each into p and
// locks it.
func lockProductionAssets(s *Server, ctx context.Context, p store.Production, ids []string) error {
	var uniq []string
	for _, id := range ids {
		if !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return nil
	}
	if s.assetStore() == nil {
		return badInput{"asset library is not enabled"}
	}
	for _, id := range uniq {
		if _, err := s.activeAsset(ctx, id); err != nil {
			return err
		}
	}
	for _, id := range uniq {
		if _, err := s.useAsset(ctx, p, id, 0); err != nil {
			// The production is not created after all: drop the locks
			// already written for it (its folder goes with it).
			if derr := s.cfg.Store.DeleteProductionAssets(context.WithoutCancel(ctx), p.ID); derr != nil {
				log.Printf("openace: delete asset locks of production %s: %v", p.ID, derr)
			}
			return err
		}
	}
	return nil
}
