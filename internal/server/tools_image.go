package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"openace/internal/catalog"
	"openace/internal/store"
	"openace/internal/tools/image"
)

// Time limits for one image; vars so tests can shorten them.
var (
	imageAPITimeout = 180 * time.Second
	imageCLITimeout = 600 * time.Second
)

const (
	maxImagePrompt   = 4000
	maxImageRefs     = 8
	maxImageRefBytes = 10 << 20
	defaultImageSize = "1080x1920"
)

var (
	imageSizeRe = regexp.MustCompile(`^\d{2,5}x\d{2,5}$`)
	engineIDRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	imageExts   = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}
)

func init() {
	agentTools["image"] = (*Server).agentImage
	agentTools["image-engines"] = (*Server).agentImageEngines
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/image-engines", s.listImageEngines)
		mux.HandleFunc("PUT /api/image-engines/{id}", s.putImageEngine)
		mux.HandleFunc("DELETE /api/image-engines/{id}", s.deleteImageEngine)
		mux.HandleFunc("POST /api/image-engines/{id}/default", s.setDefaultImageEngine)
		mux.HandleFunc("GET /api/productions/{id}/images", s.listProductionImages)
	})
}

// imageRequest is the body of `openace image`, beside the session fields.
type imageRequest struct {
	Engine string   `json:"engine"`
	Prompt string   `json:"prompt"`
	Refs   []string `json:"refs"`
	Size   string   `json:"size"`
	Out    string   `json:"out"`
}

// agentImage serves `openace image`: it checks the role and the request,
// picks an engine, makes the image into a temporary file next to out, and
// only moves it into place once it is a real image.
func (s *Server) agentImage(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	var in imageRequest
	if err := json.Unmarshal(b.Raw, &in); err != nil {
		s.agentDone(w, badInput{"JSON tidak valid"}, nil)
		return
	}
	t, p, err := s.agentToolTask(ctx, b, "image", "character-sheet", "visual-style", "carousel-design", "motion-animation")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dctx, cancel := s.detachedToolContext(r)
	defer cancel()
	res, err := s.makeImage(dctx, t, p, in)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.agentDone(w, nil, res)
}

func (s *Server) makeImage(ctx context.Context, t store.Task, p store.Production, in imageRequest) (map[string]string, error) {
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, badInput{"prompt tidak boleh kosong"}
	}
	if utf8.RuneCountInString(prompt) > maxImagePrompt {
		return nil, badInput{"prompt terlalu panjang (maks. 4000 karakter)"}
	}
	size := strings.TrimSpace(in.Size)
	if size == "" {
		size = defaultImageSize
	}
	if _, _, ok := image.ParseSize(size); !imageSizeRe.MatchString(size) || !ok {
		return nil, badInput{"ukuran harus berbentuk LEBARxTINGGI, mis. 1080x1920"}
	}
	if len(in.Refs) > maxImageRefs {
		return nil, badInput{"gambar referensi paling banyak 8"}
	}
	refs := make([]string, 0, len(in.Refs))
	refData := make([][]byte, 0, len(in.Refs))
	relRefs := make([]string, 0, len(in.Refs))
	for _, rel := range in.Refs {
		abs, err := inputFile(p, rel)
		if err != nil {
			return nil, err
		}
		data, err := readRef(abs, rel)
		if err != nil {
			return nil, err
		}
		refs = append(refs, abs)
		refData = append(refData, data)
		relRefs = append(relRefs, filepath.ToSlash(filepath.Clean(rel)))
	}
	outRel := strings.TrimSpace(in.Out)
	if outRel == "" {
		return nil, badInput{"out wajib diisi"}
	}
	if !imageExts[strings.ToLower(filepath.Ext(outRel))] {
		return nil, badInput{"out harus berakhiran .png, .jpg, .jpeg, atau .webp"}
	}
	eng, err := s.pickImageEngine(ctx, strings.TrimSpace(in.Engine), p, t)
	if err != nil {
		return nil, err
	}
	// The CLI template asks for a PNG; nothing is converted.
	if eng.Kind == "cli" && strings.ToLower(filepath.Ext(outRel)) != ".png" {
		return nil, badInput{"mesin CLI hanya bisa menulis .png"}
	}
	gen, timeout, err := s.imageEngine(ctx, eng)
	if err != nil {
		return nil, err
	}
	// Checked now, created only once the image exists (writeImageOut).
	outAbs, outClean, err := outputPath(p, outRel)
	if err != nil {
		return nil, err
	}
	req := image.Request{Prompt: prompt, Refs: refs, RefData: refData, Size: size, Dir: p.Dir, Model: eng.Model}
	if eng.Kind == "cli" {
		// The CLI writes here; the engine reads it back without following
		// symlinks, and this path is never renamed into place.
		f, err := os.CreateTemp(p.Dir, ".openace-img-*.png")
		if err != nil {
			return nil, err
		}
		req.Out = f.Name()
		f.Close()
		defer os.Remove(req.Out)
	}
	gctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := gen.Generate(gctx, req)
	if err != nil {
		return nil, imageError(err)
	}
	if image.Sniff(res.Data) == "" {
		return nil, toolFailed{image.ErrNoOutput.Error()}
	}
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return nil, err
	}
	if err := writeImageOut(p, outRel, outAbs, res.Data); err != nil {
		return nil, err
	}
	if err := s.toolStillCurrent(ctx, t); err != nil {
		return nil, err
	}
	model := res.Model
	if model == "" {
		model = eng.Model
	}
	if err := s.cfg.Store.AddImageLog(ctx, store.ImageLog{
		ProductionID: p.ID, TaskID: t.ID, EngineID: eng.ID, Model: model, Prompt: prompt,
		Refs: relRefs, Size: size, Seed: res.Seed, Out: outClean,
	}); err != nil {
		return nil, err
	}
	if _, err := s.recordArtifact(ctx, t, outClean, "image", "tool:image:"+eng.ID); err != nil {
		return nil, err
	}
	return map[string]string{"out": outClean, "engine": eng.ID, "model": model}, nil
}

// readRef reads a reference image once, without following a symlink: a
// regular file of at most 10 MiB that is a PNG, JPEG or WebP by its magic
// bytes. API engines get these bytes, never the path.
func readRef(abs, rel string) ([]byte, error) {
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, badInput{errFileAbsent + ": " + rel}
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, badInput{errFileAbsent + ": " + rel}
	}
	if fi.Size() > maxImageRefBytes {
		return nil, badInput{"gambar referensi terlalu besar (maks. 10 MiB): " + rel}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxImageRefBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxImageRefBytes {
		return nil, badInput{"gambar referensi terlalu besar (maks. 10 MiB): " + rel}
	}
	if image.Sniff(b) == "" {
		return nil, badInput{"gambar referensi harus PNG, JPEG, atau WebP: " + rel}
	}
	return b, nil
}

// outputPath checks rel as an image output inside production p without
// creating anything: the resolved absolute path and rel cleaned. An
// existing path there must be a regular file.
func outputPath(p store.Production, rel string) (abs, clean string, err error) {
	abs, err = store.SafeJoin(p.Dir, rel)
	if err != nil {
		return "", "", badInput{err.Error()}
	}
	if fi, err := os.Lstat(abs); err == nil && !fi.Mode().IsRegular() {
		return "", "", badInput{"path output bukan file biasa: " + rel}
	}
	return abs, filepath.ToSlash(filepath.Clean(rel)), nil
}

// errOutputMoved is the output path resolving elsewhere than when it was
// checked: something swapped a folder or file while the tool ran.
var errOutputMoved = badInput{"path output berubah selama alat berjalan"}

// writeImageOut puts data at rel in production p. Every step goes through
// os.Root handles, so no symlink can lead outside p.Dir: it creates the
// folder, writes a temp file the server holds open (mode 0644, checked
// with Fstat), checks that rel still resolves to outAbs, and renames
// inside the opened folder.
func writeImageOut(p store.Production, rel, outAbs string, data []byte) error {
	same := func() bool {
		again, err := store.SafeJoin(p.Dir, rel)
		return err == nil && again == outAbs
	}
	moved := func(err error) error {
		if !same() {
			return errOutputMoved
		}
		return err
	}
	if !same() {
		return errOutputMoved
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	clean := filepath.Clean(rel)
	dirRel, base := filepath.Dir(clean), filepath.Base(clean)
	if err := root.MkdirAll(dirRel, 0o755); err != nil {
		return moved(err)
	}
	dir, err := root.OpenRoot(dirRel)
	if err != nil {
		return moved(err)
	}
	defer dir.Close()
	if fi, err := dir.Lstat(base); err == nil && !fi.Mode().IsRegular() {
		return errOutputMoved
	}
	name := ".openace-img-" + rand.Text() + filepath.Ext(base)
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return moved(err)
	}
	defer dir.Remove(name) // fails harmlessly once renamed
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		var fi os.FileInfo
		if fi, err = f.Stat(); err == nil && (!fi.Mode().IsRegular() || fi.Size() != int64(len(data))) {
			err = errors.New("file sementara gambar berubah")
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if !same() {
		return errOutputMoved
	}
	if d, err := filepath.EvalSymlinks(filepath.Dir(filepath.Join(filepath.Dir(outAbs), name))); err != nil || d != filepath.Dir(outAbs) {
		return errOutputMoved
	}
	return dir.Rename(name, base)
}

// imageError maps an engine's error for agentDone.
func imageError(err error) error {
	var in image.InputError
	var failed image.ProviderError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errToolTimeout
	case errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &in):
		return badInput{in.Msg}
	case errors.As(err, &failed):
		return toolFailed{failed.Msg}
	}
	return toolFailed{"mesin gambar gagal: " + err.Error()}
}

// pickImageEngine chooses the engine for an image: the one the agent named,
// else the production's, else the team's for the task's role, else the
// default. An engine named but missing is the caller's error (400).
func (s *Server) pickImageEngine(ctx context.Context, named string, p store.Production, t store.Task) (store.ImageEngine, error) {
	id := named
	if id == "" {
		id = p.ImageEngine
	}
	if id == "" && s.cfg.Library != nil && p.TemplateID != "" {
		team, err := s.cfg.Library.Team(ctx, p.TemplateID)
		switch {
		case err == nil:
			id = team.ImageEngines[t.RoleID]
		case !errors.Is(err, catalog.ErrNotFound):
			return store.ImageEngine{}, err
		}
	}
	if id == "" {
		e, err := s.cfg.Store.DefaultImageEngine(ctx)
		if errors.Is(err, store.ErrNotFound) {
			return store.ImageEngine{}, badInput{"belum ada mesin gambar default"}
		}
		return e, err
	}
	e, err := s.cfg.Store.GetImageEngine(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.ImageEngine{}, badInput{"mesin gambar tidak dikenal: " + id}
	}
	return e, err
}

// imageEngine builds e's engine and its time limit. The key goes only into
// the engine, which sends it only in the provider's request header.
func (s *Server) imageEngine(ctx context.Context, e store.ImageEngine) (image.Engine, time.Duration, error) {
	switch {
	case e.Kind == "cli":
		return image.CLI{Command: e.Command}, imageCLITimeout, nil
	case e.Kind == "api" && e.Provider == "gemini":
		key, err := s.Credential(ctx, "gemini")
		if errors.Is(err, ErrNoCredential) {
			return nil, 0, badInput{err.Error()}
		}
		if err != nil {
			return nil, 0, err
		}
		return image.Gemini{BaseURL: s.cfg.GeminiBaseURL, Key: key}, imageAPITimeout, nil
	case e.Kind == "api" && e.Provider == "openai":
		// A local OpenAI-compatible bridge needs no key.
		key, err := s.Credential(ctx, "openai")
		if err != nil && !errors.Is(err, ErrNoCredential) && s.cfg.Secrets != nil {
			return nil, 0, err
		}
		if err != nil {
			key = ""
		}
		// The key goes only to api.openai.com: an engine's own base URL
		// (a local bridge, or whoever listens there) gets none. The
		// config base URL is a test hook, trusted like the default.
		base := e.BaseURL
		if base != "" {
			if !openAIKeyAllowed(base) {
				key = ""
			}
		} else {
			base = s.cfg.OpenAIBaseURL
		}
		return image.OpenAI{BaseURL: base, Key: key}, imageAPITimeout, nil
	}
	return nil, 0, toolFailed{"mesin gambar " + e.ID + " tidak bisa dijalankan: jenis atau provider tidak dikenal"}
}

// openAIKeyAllowed reports whether an OpenAI engine at base may get the
// stored openai key: only https://api.openai.com ("" is that default).
func openAIKeyAllowed(base string) bool {
	if base == "" {
		return true
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Host)
	return host == "api.openai.com" || host == "api.openai.com:443"
}

func (s *Server) agentImageEngines(w http.ResponseWriter, r *http.Request, b agentBody) {
	ctx := r.Context()
	if _, err := s.agentTask(ctx, b, false); err != nil {
		s.agentDone(w, err, nil)
		return
	}
	list, err := s.cfg.Store.ListImageEngines(ctx)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	type item struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		IsDefault bool   `json:"isDefault"`
	}
	out := make([]item, 0, len(list))
	for _, e := range list {
		out = append(out, item{e.ID, e.Name, e.Kind, e.IsDefault})
	}
	s.agentDone(w, nil, out)
}

// engineView is an image engine as the UI sees it.
type engineView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	BaseURL   string `json:"baseUrl"`
	Command   string `json:"command"`
	IsDefault bool   `json:"isDefault"`
}

func (s *Server) listImageEngines(w http.ResponseWriter, r *http.Request) {
	list, err := s.cfg.Store.ListImageEngines(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "gagal membaca mesin gambar")
		return
	}
	out := make([]engineView, 0, len(list))
	for _, e := range list {
		out = append(out, engineView{e.ID, e.Name, e.Kind, e.Provider, e.Model, e.BaseURL, e.Command, e.IsDefault})
	}
	writeJSON(w, http.StatusOK, out)
}

// putImageEngine adds or changes an engine. Fields the kind does not use
// are cleared; the default flag is set only through .../default.
func (s *Server) putImageEngine(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !engineIDRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "ID mesin harus huruf kecil, angka, atau tanda hubung (maks. 32 karakter)")
		return
	}
	var body struct {
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		BaseURL  string `json:"baseUrl"`
		Command  string `json:"command"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	e := store.ImageEngine{ID: id, Name: strings.TrimSpace(body.Name), Kind: strings.TrimSpace(body.Kind), Model: strings.TrimSpace(body.Model)}
	bad := func(msg string) { writeError(w, http.StatusBadRequest, msg) }
	switch {
	case e.Name == "":
		bad("nama mesin wajib diisi")
		return
	case utf8.RuneCountInString(e.Name) > 80:
		bad("nama mesin terlalu panjang (maks. 80 karakter)")
		return
	case utf8.RuneCountInString(e.Model) > 200:
		bad("model terlalu panjang (maks. 200 karakter)")
		return
	}
	switch e.Kind {
	case "api":
		e.Provider = strings.TrimSpace(body.Provider)
		if e.Provider != "gemini" && e.Provider != "openai" {
			bad("provider mesin API harus gemini atau openai")
			return
		}
		if base := strings.TrimSpace(body.BaseURL); e.Provider == "openai" && base != "" {
			u, err := url.Parse(base)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				bad("baseUrl harus URL http atau https")
				return
			}
			e.BaseURL = strings.TrimRight(base, "/")
		}
	case "cli":
		cmd := strings.TrimSpace(body.Command)
		switch {
		case cmd == "":
			bad("perintah wajib diisi untuk mesin CLI")
			return
		case utf8.RuneCountInString(cmd) > 4000:
			bad("perintah terlalu panjang (maks. 4000 karakter)")
			return
		case !strings.Contains(cmd, "{out}"):
			bad("perintah harus memuat {out}")
			return
		}
		if err := image.CheckTemplate(cmd); err != nil {
			bad("perintah tidak valid: " + err.Error())
			return
		}
		e.Command = cmd
	default:
		bad("jenis mesin harus api atau cli")
		return
	}
	if err := s.cfg.Store.PutImageEngine(r.Context(), e); err != nil {
		writeError(w, http.StatusInternalServerError, "gagal menyimpan mesin gambar")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteImageEngine(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.Store.DeleteImageEngine(r.Context(), r.PathValue("id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrDefaultImageEngine):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "mesin gambar tidak ditemukan")
	default:
		writeError(w, http.StatusInternalServerError, "gagal menghapus mesin gambar")
	}
}

func (s *Server) setDefaultImageEngine(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.Store.SetDefaultImageEngine(r.Context(), r.PathValue("id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "mesin gambar tidak ditemukan")
	default:
		writeError(w, http.StatusInternalServerError, "gagal mengubah mesin default")
	}
}

// listProductionImages serves a production's image log.
func (s *Server) listProductionImages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := s.cfg.Store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "produksi tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "gagal membaca produksi")
		return
	}
	logs, err := s.cfg.Store.ListImageLog(ctx, p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "gagal membaca log gambar")
		return
	}
	type item struct {
		ID        string    `json:"id"`
		TaskID    string    `json:"taskId"`
		EngineID  string    `json:"engineId"`
		Model     string    `json:"model"`
		Prompt    string    `json:"prompt"`
		Refs      []string  `json:"refs"`
		Size      string    `json:"size"`
		Seed      string    `json:"seed"`
		Out       string    `json:"out"`
		CreatedAt time.Time `json:"createdAt"`
	}
	out := make([]item, 0, len(logs))
	for _, l := range logs {
		out = append(out, item{l.ID, l.TaskID, l.EngineID, l.Model, l.Prompt, l.Refs, l.Size, l.Seed, l.Out, l.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}
