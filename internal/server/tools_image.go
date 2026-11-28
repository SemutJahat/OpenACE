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
	"time"
	"unicode/utf8"

	"openace/internal/catalog"
	"openace/internal/safeopen"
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
		s.agentDone(w, badInput{"invalid JSON"}, nil)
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
		return nil, badInput{"the prompt must not be empty"}
	}
	if utf8.RuneCountInString(prompt) > maxImagePrompt {
		return nil, badInput{"the prompt is too long (max 4000 characters)"}
	}
	size := strings.TrimSpace(in.Size)
	if size == "" {
		size = defaultImageSize
	}
	if _, _, ok := image.ParseSize(size); !imageSizeRe.MatchString(size) || !ok {
		return nil, badInput{"size must be WIDTHxHEIGHT, e.g. 1080x1920"}
	}
	if len(in.Refs) > maxImageRefs {
		return nil, badInput{"at most 8 reference images"}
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
		return nil, badInput{"out is required"}
	}
	if !imageExts[strings.ToLower(filepath.Ext(outRel))] {
		return nil, badInput{"out must end in .png, .jpg, .jpeg, or .webp"}
	}
	eng, err := s.pickImageEngine(ctx, strings.TrimSpace(in.Engine), p, t)
	if err != nil {
		return nil, err
	}
	// The CLI template asks for a PNG; nothing is converted.
	if eng.Kind == "cli" && strings.ToLower(filepath.Ext(outRel)) != ".png" {
		return nil, badInput{"the CLI engine can only write .png"}
	}
	_, timeout, err := s.imageEngineWith(eng, "")
	if err != nil {
		return nil, err
	}
	// A Gemini engine needs a key; asked before any output work.
	if imageKeyProvider(eng) == "gemini" {
		if _, err := s.Credential(ctx, "gemini"); errors.Is(err, ErrNoCredential) {
			return nil, badInput{err.Error()}
		} else if err != nil {
			return nil, err
		}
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
	res, err := s.generateImage(gctx, eng, req)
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
	f, err := safeopen.NoFollow(abs)
	if err != nil {
		return nil, badInput{errFileAbsent + ": " + rel}
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, badInput{errFileAbsent + ": " + rel}
	}
	if fi.Size() > maxImageRefBytes {
		return nil, badInput{"the reference image is too large (max 10 MiB): " + rel}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxImageRefBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxImageRefBytes {
		return nil, badInput{"the reference image is too large (max 10 MiB): " + rel}
	}
	if image.Sniff(b) == "" {
		return nil, badInput{"the reference image must be PNG, JPEG, or WebP: " + rel}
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
		return "", "", badInput{"output path is not a regular file: " + rel}
	}
	return abs, filepath.ToSlash(filepath.Clean(rel)), nil
}

// errOutputMoved is the output path resolving elsewhere than when it was
// checked: something swapped a folder or file while the tool ran.
var errOutputMoved = badInput{"the output path changed while the tool was running"}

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
			err = errors.New("the temporary image file changed")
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
	return toolFailed{"image engine failed: " + err.Error()}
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
			return store.ImageEngine{}, badInput{"no default image engine yet"}
		}
		return e, err
	}
	e, err := s.cfg.Store.GetImageEngine(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.ImageEngine{}, badInput{"unknown image engine: " + id}
	}
	return e, err
}

// imageKeyProvider is the provider whose stored key e's calls use:
// "gemini", "openai" when its key may be sent to e's base URL, else "" (a
// CLI, or a keyless local bridge).
func imageKeyProvider(e store.ImageEngine) string {
	switch {
	case usesEmbeddedBridge(e):
		return ""
	case e.Kind == "api" && e.Provider == "gemini":
		return "gemini"
	case e.Kind == "api" && e.Provider == "openai" && openAIKeyAllowed(e.BaseURL):
		return "openai"
	}
	return ""
}

// imageEngineWith builds e's engine with key and its time limit. The key
// goes only into the engine, which sends it only in the provider's request
// header.
func (s *Server) imageEngineWith(e store.ImageEngine, key string) (image.Engine, time.Duration, error) {
	switch {
	case usesEmbeddedBridge(e):
		// The embedded Antigravity bridge gets its own key, never a stored
		// one. It answers b64_json; should an image come as a URL on the
		// bridge's own address, the key also unlocks it.
		base := s.bridgeBase()
		if s.cfg.Bridge == nil || base == "" {
			return nil, 0, toolFailed{errBridgeOff}
		}
		return image.OpenAI{BaseURL: base, Key: s.cfg.Bridge.Key(), KeyOnSameHostDownload: true}, imageAPITimeout, nil
	case e.Kind == "cli":
		return image.CLI{Command: e.Command}, imageCLITimeout, nil
	case e.Kind == "api" && e.Provider == "gemini":
		return image.Gemini{BaseURL: s.cfg.GeminiBaseURL, Key: key}, imageAPITimeout, nil
	case e.Kind == "api" && e.Provider == "openai":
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
	return nil, 0, toolFailed{"image engine " + e.ID + " cannot run: unknown kind or provider"}
}

// generateImage runs req on e under ctx: through the provider's accounts in
// order (WithAccount) when e uses a stored key, else once without one. An
// OpenAI engine with no stored key is called without one, as a local
// bridge may need none.
func (s *Server) generateImage(ctx context.Context, e store.ImageEngine, req image.Request) (image.Result, error) {
	var res image.Result
	gen := func(key string) error {
		g, _, err := s.imageEngineWith(e, key)
		if err != nil {
			return err
		}
		r, err := g.Generate(ctx, req)
		if err == nil {
			res = r
		}
		return err
	}
	prov := imageKeyProvider(e)
	if prov == "" || (prov == "openai" && s.cfg.Secrets == nil) {
		return res, gen("")
	}
	err := s.WithAccount(ctx, prov, useImage, gen)
	if prov == "openai" && errors.Is(err, ErrNoCredential) {
		err = gen("")
	}
	return res, err
}

// legacyBridgeBase is where the gemini-bridge engine pointed before the
// bridge was embedded (an external gsb).
const legacyBridgeBase = "http://127.0.0.1:20133"

// usesEmbeddedBridge reports whether e is the built-in gemini-bridge engine
// on its built-in address ("" now, or the old external gsb's), which means
// the embedded bridge. An address the owner set keeps the plain OpenAI
// behaviour.
func usesEmbeddedBridge(e store.ImageEngine) bool {
	if e.ID != "gemini-bridge" || e.Kind != "api" || e.Provider != "openai" {
		return false
	}
	base := strings.TrimRight(e.BaseURL, "/")
	return base == "" || base == legacyBridgeBase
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
		writeError(w, http.StatusInternalServerError, "could not read the image engines")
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
		writeError(w, http.StatusBadRequest, "engine ID must be lowercase letters, digits, or hyphens (max 32 characters)")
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
		bad("engine name is required")
		return
	case utf8.RuneCountInString(e.Name) > 80:
		bad("engine name is too long (max 80 characters)")
		return
	case utf8.RuneCountInString(e.Model) > 200:
		bad("model is too long (max 200 characters)")
		return
	}
	switch e.Kind {
	case "api":
		e.Provider = strings.TrimSpace(body.Provider)
		if e.Provider != "gemini" && e.Provider != "openai" {
			bad("the API engine provider must be gemini or openai")
			return
		}
		if base := strings.TrimSpace(body.BaseURL); e.Provider == "openai" && base != "" {
			u, err := url.Parse(base)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				bad("baseUrl must be an http or https URL")
				return
			}
			e.BaseURL = strings.TrimRight(base, "/")
		}
	case "cli":
		cmd := strings.TrimSpace(body.Command)
		switch {
		case cmd == "":
			bad("a command is required for a CLI engine")
			return
		case utf8.RuneCountInString(cmd) > 4000:
			bad("the command is too long (max 4000 characters)")
			return
		case !strings.Contains(cmd, "{out}"):
			bad("the command must contain {out}")
			return
		}
		if err := image.CheckTemplate(cmd); err != nil {
			bad("invalid command: " + err.Error())
			return
		}
		e.Command = cmd
	default:
		bad("engine kind must be api or cli")
		return
	}
	if err := s.cfg.Store.PutImageEngine(r.Context(), e); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the image engine")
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
		writeError(w, http.StatusNotFound, "image engine not found")
	default:
		writeError(w, http.StatusInternalServerError, "could not delete the image engine")
	}
}

func (s *Server) setDefaultImageEngine(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.Store.SetDefaultImageEngine(r.Context(), r.PathValue("id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "image engine not found")
	default:
		writeError(w, http.StatusInternalServerError, "could not change the default engine")
	}
}

// listProductionImages serves a production's image log.
func (s *Server) listProductionImages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := s.cfg.Store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the production")
		return
	}
	logs, err := s.cfg.Store.ListImageLog(ctx, p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the image log")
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
