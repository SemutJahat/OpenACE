package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"openace/internal/catalog"
	"openace/internal/masterdata"
	"openace/internal/pipeline"
	"openace/internal/store"
	"openace/internal/tools/tts"
)

const (
	errTitleVideoKey    = "the ElevenLabs key is not set on the Agents page"
	errTitleVideoGemKey = "the Gemini key is not set on the Agents page"
	errTitleVideoVoice  = "choose a voice for this persona, or a default voice on the Agents page"
	maxBriefFile        = 10 << 20
)

// titleVideoInput is what makes a judul-ke-video production. Date and
// Direction are empty for manual productions.
type titleVideoInput struct {
	Title, Goal, Date, Direction, PersonaID, CopywritingID, VisualStyleID, Language, ImageEngine, DirectorProfileID string
	Platforms                                                                                                       []string
	Roles                                                                                                           map[string]string
	// AssetIDs are copied into the production and locked, as for every team.
	AssetIDs []string
	// Prepare runs after the brief files are written.
	Prepare func(ctx context.Context, p store.Production) error
}

func titleVideoBrief(in titleVideoInput, persona store.Persona, cw store.Copywriting, vs store.VisualStyle) string {
	goal := strings.TrimSpace(in.Goal)
	if goal == "" {
		goal = "(not set)"
	}
	return fmt.Sprintf("Make a video from the title below.\n\nTitle: %s\nGoal: %s\nPersona: %s\nCopywriting: %s\nVisual style: %s\n\nThe full material is in the brief/ folder.",
		in.Title, goal, persona.Name, cw.Name, vs.Name)
}

// startTitleVideo checks everything, then creates the production. A failure
// returns an HTTP code and message and creates nothing; success has code 0.
func (s *Server) startTitleVideo(ctx context.Context, in titleVideoInput) (store.Production, []store.Task, int, string) {
	fail := func(code int, msg string) (store.Production, []store.Task, int, string) {
		return store.Production{}, nil, code, msg
	}
	internal := func(err error) (store.Production, []store.Task, int, string) {
		return fail(http.StatusInternalServerError, err.Error())
	}
	e, lib, st := s.cfg.Pipeline, s.cfg.Library, s.cfg.Store
	if e == nil {
		return fail(http.StatusServiceUnavailable, "the pipeline is not available yet")
	}
	if lib == nil {
		return fail(http.StatusServiceUnavailable, errNoLibrary)
	}
	tpl, err := lib.Team(ctx, catalog.TitleVideoTeam)
	if errors.Is(err, catalog.ErrNotFound) {
		return fail(http.StatusConflict, "team "+catalog.TitleVideoTeam+" does not exist; restart OpenACE to restore it")
	} else if err != nil {
		return internal(err)
	}
	persona, err := st.GetPersona(ctx, in.PersonaID)
	if errors.Is(err, store.ErrNotFound) {
		return fail(http.StatusBadRequest, errNoPersona)
	} else if err != nil {
		return internal(err)
	}
	cw, err := st.GetCopywriting(ctx, in.CopywritingID)
	if errors.Is(err, store.ErrNotFound) {
		return fail(http.StatusBadRequest, errNoCopywriting)
	} else if err != nil {
		return internal(err)
	}
	vs, err := st.GetVisualStyle(ctx, in.VisualStyleID)
	if errors.Is(err, store.ErrNotFound) {
		return fail(http.StatusBadRequest, errNoVisualStyle)
	} else if err != nil {
		return internal(err)
	}
	if _, err := s.Credential(ctx, "elevenlabs"); errors.Is(err, ErrNoCredential) {
		return fail(http.StatusBadRequest, errTitleVideoKey)
	} else if err != nil {
		return internal(err)
	}
	voice, msg, err := s.resolveTitleVideoVoice(ctx, persona)
	if err != nil {
		return internal(err)
	} else if msg != "" {
		return fail(http.StatusBadRequest, msg)
	}
	roles, msg, err := s.resolveTitleVideoRoles(ctx, tpl, in.Roles)
	if err != nil {
		return internal(err)
	} else if msg != "" {
		return fail(http.StatusBadRequest, msg)
	}
	if code, msg := s.checkAssetsAndEngine(ctx, in.AssetIDs, in.ImageEngine); code != 0 {
		return fail(code, msg)
	}
	remotion, err := s.teamUsesRemotion(ctx, tpl)
	if err != nil {
		return internal(err)
	}
	if remotion && s.cfg.Render == nil {
		log.Printf("openace: team %s uses Remotion, but Remotion is not available; remotion/ is left empty", tpl.ID)
		remotion = false
	}
	root, err := productionsRoot()
	if err != nil {
		return fail(http.StatusInternalServerError, "production folder: "+err.Error())
	}
	lang := strings.TrimSpace(in.Language)
	if lang == "" {
		lang = "id"
	}
	np := pipeline.NewProduction{
		Title: in.Title, Brief: titleVideoBrief(in, persona, cw, vs), TeamID: tpl.ID, Kind: "content", Language: lang,
		PersonaID: persona.ID, CopywritingID: cw.ID, VisualStyleID: vs.ID, ImageEngine: strings.TrimSpace(in.ImageEngine),
		Platforms: in.Platforms, Roles: roles, Root: root,
		Prepare: func(ctx context.Context, p store.Production) error {
			if err := s.writeTitleVideoBrief(p, in, persona, cw, vs, voice); err != nil {
				return err
			}
			if len(in.AssetIDs) > 0 {
				if err := lockAssets(s, ctx, p, in.AssetIDs); err != nil {
					return err
				}
			}
			if remotion {
				if err := s.cfg.Render.PrepareProduction(p.Dir); err != nil {
					log.Printf("openace: remotion folder of production %s could not be prepared yet: %v", p.ID, err)
				}
			}
			if in.Prepare != nil {
				return in.Prepare(ctx, p)
			}
			return nil
		},
	}
	p, tasks, err := e.NewProduction(ctx, np)
	defer s.flushProductions()
	if err != nil && p.ID == "" {
		var bad badInput
		if errors.As(err, &bad) || errors.Is(err, pipeline.ErrBadInput) {
			return fail(http.StatusBadRequest, err.Error())
		}
		return internal(err)
	}
	// A scheduling error after the production exists is not the request's
	// fault: its tasks show what happened.
	if p2, err := st.GetProduction(ctx, p.ID); err == nil {
		p = p2
	}
	if ts, err := st.ListTasks(ctx, p.ID); err == nil {
		tasks = ts
	}
	return p, tasks, 0, ""
}

// writeTitleVideoBrief writes <production>/brief/. voice is the resolved voice
// reference (the persona's, else tts.voice), written to brief/voice.txt.
func (s *Server) writeTitleVideoBrief(p store.Production, in titleVideoInput, persona store.Persona, cw store.Copywriting, vs store.VisualStyle, voice string) error {
	dir := filepath.Join(p.Dir, "brief")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	goal := strings.TrimSpace(in.Goal)
	if goal == "" {
		goal = "(not set)"
	}
	var item strings.Builder
	fmt.Fprintf(&item, "# %s\n\nGoal: %s\n", in.Title, goal)
	if in.Date != "" {
		fmt.Fprintf(&item, "Publish date: %s\n", in.Date)
	}
	if d := strings.TrimSpace(in.Direction); d != "" {
		fmt.Fprintf(&item, "Arahan: %s\n", d)
	}
	for name, content := range map[string]string{
		"item.md": item.String(), "persona.md": personaMD(persona), "copywriting.md": copywritingMD(cw),
		"visual.md": visualMD(vs), "voice.txt": voice,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	if persona.Logo != "" && persona.Logo == filepath.Base(persona.Logo) {
		if pd := s.personaDir(persona.ID); pd != "" {
			if err := copyRegular(filepath.Join(pd, persona.Logo), filepath.Join(dir, "logo"+filepath.Ext(persona.Logo))); err != nil {
				return err
			}
		}
	}
	if root, id := s.cfg.MasterDataRoot, vs.ID; root != "" && id != "" && filepath.Base(id) == id && id != "." && id != ".." {
		src := filepath.Join(root, "visual", id)
		if fi, err := os.Lstat(src); err == nil && fi.IsDir() {
			vdir := filepath.Join(dir, "visual")
			if err := os.MkdirAll(vdir, 0o755); err != nil {
				return err
			}
			for _, name := range vs.Frames {
				if !frameNameRe.MatchString(name) {
					continue
				}
				if err := copyRegular(filepath.Join(src, name), filepath.Join(vdir, name)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// copyRegular copies the regular file src to dst. A missing file, a symlink
// or anything else that is not a regular file is skipped without an error.
func copyRegular(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxBriefFile {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return nil
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(in, maxBriefFile)); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// resolveTitleVideoVoice picks the persona's voice, else tts.voice, and checks
// it can be spoken. A non-empty msg is a blocker; err is an internal failure.
func (s *Server) resolveTitleVideoVoice(ctx context.Context, persona store.Persona) (voice, msg string, err error) {
	var pid masterdata.PersonaIdentity
	if len(persona.Identity) > 0 {
		_ = json.Unmarshal(persona.Identity, &pid)
	}
	voice = strings.TrimSpace(pid.Voice)
	if voice == "" {
		v, err := s.cfg.Store.GetSetting(ctx, "tts.voice")
		if err != nil {
			return "", "", err
		}
		voice = strings.TrimSpace(v)
	}
	if voice == "" {
		return "", errTitleVideoVoice, nil
	}
	ref, err := tts.ParseVoiceRef(voice)
	if err != nil {
		var ie tts.InputError
		if errors.As(err, &ie) {
			return "", ie.Msg, nil
		}
		return "", "", err
	}
	// A Gemini voice speaks through Gemini (ElevenLabs only times the words).
	if ref.Provider == tts.ProviderGemini {
		if _, err := s.Credential(ctx, "gemini"); errors.Is(err, ErrNoCredential) {
			return "", errTitleVideoGemKey, nil
		} else if err != nil {
			return "", "", err
		}
	}
	return ref.String(), "", nil
}

// resolveTitleVideoRoles gives every role of the team a profile that exists:
// the request's, the team's, then the role's default. A non-empty msg is a
// blocker; err is an internal failure.
func (s *Server) resolveTitleVideoRoles(ctx context.Context, tpl catalog.Team, req map[string]string) (map[string]string, string, error) {
	lib, st := s.cfg.Library, s.cfg.Store
	roles := map[string]string{}
	for _, stg := range tpl.Stages {
		if _, done := roles[stg.Role]; done {
			continue
		}
		id := strings.TrimSpace(req[stg.Role])
		if id == "" {
			id = strings.TrimSpace(tpl.Roles[stg.Role])
		}
		if id == "" {
			role, err := lib.Role(ctx, stg.Role)
			if err != nil && !errors.Is(err, catalog.ErrNotFound) {
				return nil, "", err
			}
			id = strings.TrimSpace(role.DefaultProfileID)
		}
		if id == "" {
			return nil, "role " + stg.Role + " has no profile yet", nil
		}
		if _, err := st.GetProfile(ctx, id); errors.Is(err, store.ErrNotFound) {
			return nil, "profile for role " + stg.Role + " not found", nil
		} else if err != nil {
			return nil, "", err
		}
		roles[stg.Role] = id
	}
	return roles, "", nil
}
