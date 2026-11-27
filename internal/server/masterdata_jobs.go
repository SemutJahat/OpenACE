package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"openace/internal/catalog"
	"openace/internal/masterdata"
	"openace/internal/pipeline"
	"openace/internal/store"
	"openace/internal/tools/fetch"
)

const (
	// maxJobVideos is how many videos one analysis job may take.
	maxJobVideos = 10
	// minVisualVideos is how many videos a visual job needs, before and
	// after dropping known ones.
	minVisualVideos = 2

	errJobKind      = "unknown analysis kind"
	errJobNoVideo   = "add at least one video"
	errVisualFew    = "a visual style needs at least 2 videos"
	errVisualFewNew = "a visual style needs at least 2 new videos"
	errPickProfile  = "choose an agent profile"
	errNoProfile    = "profile not found"

	reasonDouble  = "duplicate"
	reasonRunning = "being analyzed"
	reasonSeen    = "already analyzed"
)

var errJobTooMany = fmt.Sprintf("at most %d videos per job", maxJobVideos)

// errJobRace means a job started since the request was checked took one of
// its videos.
var errJobRace = errors.New("a video is being analyzed by another job; try again")

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/masterdata/{kind}/jobs", s.startMasterJob)
	})
}

// jobSkip is a video a job request dropped, and why.
type jobSkip struct {
	Video  string `json:"video"`
	Reason string `json:"reason"`
}

// jobVideo is one video of a job request: a link or an upload, with its
// source key ("" for a link that only resolves once fetched).
type jobVideo struct {
	url    string
	upload *pendingVideo
	key    string
}

// label names v to the owner: its link or the upload's file name.
func (v jobVideo) label() string {
	if v.upload != nil {
		return v.upload.meta.FileName
	}
	return v.url
}

// seenReason is the skip reason of a video recorded as analysed.
func seenReason(sn store.Seen) string {
	switch {
	case sn.EntryName == "":
		return reasonSeen
	case sn.Result == "same":
		return reasonSeen + ": same as " + sn.EntryName
	default:
		return reasonSeen + ": saved as " + sn.EntryName
	}
}

// fileSHA256 is the hex SHA-256 of the file at p, read as a stream.
func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return "", badInput{errUploadGone}
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// jobBrief is an analysis job's brief: the videos to analyse, those
// dropped and, for Visual, the style name the owner asked for.
func jobBrief(kind string, urls []string, vids []pendingVideo, skipped []jobSkip, name string) string {
	var b strings.Builder
	b.WriteString("## Video\n\n")
	for _, u := range urls {
		fmt.Fprintf(&b, "- %s\n", u)
	}
	for _, v := range vids {
		fmt.Fprintf(&b, "- %s (upload %s)\n", v.rel, v.meta.FileName)
	}
	if len(skipped) > 0 {
		b.WriteString("\n## Skipped\n\n")
		for _, sk := range skipped {
			fmt.Fprintf(&b, "- %s: %s\n", sk.Video, sk.Reason)
		}
	}
	if kind == "visual" && name != "" {
		fmt.Fprintf(&b, "\n## Style name\n\n%s\n", name)
	}
	return b.String()
}

// startMasterJob starts a copywriting or visual analysis job on the request's
// videos, minus those repeated, already analysed or being analysed.
func (s *Server) startMasterJob(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	teamID, ok := catalog.MasterTeam[kind]
	if !ok {
		writeError(w, http.StatusNotFound, errJobKind)
		return
	}
	roleID := catalog.MasterRole[kind]
	e := s.pipelineOr503(w)
	if e == nil {
		return
	}
	lib := s.cfg.Library
	if lib == nil {
		writeError(w, http.StatusServiceUnavailable, errNoLibrary)
		return
	}
	var req struct {
		SourceURLs   []string `json:"sourceUrls"`
		SourceVideos []string `json:"sourceVideos"`
		ProfileID    string   `json:"profileId"`
		Name         string   `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()

	// Validate and count, before any upload is read.
	var urls []string
	for _, raw := range req.SourceURLs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		u, err := fetch.AllowedURL(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		urls = append(urls, u)
	}
	total := len(urls)
	for _, tok := range req.SourceVideos {
		if strings.TrimSpace(tok) != "" {
			total++
		}
	}
	switch {
	case total == 0:
		writeError(w, http.StatusBadRequest, errJobNoVideo)
		return
	case total > maxJobVideos:
		writeError(w, http.StatusBadRequest, errJobTooMany)
		return
	case kind == "visual" && total < minVisualVideos:
		writeError(w, http.StatusBadRequest, errVisualFew)
		return
	}
	tokens, err := cleanSourceVideoTokens(req.SourceVideos, maxJobVideos)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	vids, err := s.loadUploads(tokens)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Only a visual job takes a name, on one line.
	name := ""
	if kind == "visual" {
		name = strings.Join(strings.Fields(req.Name), " ")
	}
	if utf8.RuneCountInString(name) > masterNameMax {
		writeError(w, http.StatusBadRequest, errMasterNameBad)
		return
	}

	// Every video's source key; an upload made before hashing is hashed now.
	videos := make([]jobVideo, 0, total)
	for _, u := range urls {
		key, _ := masterdata.SourceKeyFromURL(u)
		videos = append(videos, jobVideo{url: u, key: key})
	}
	for i := range vids {
		if vids[i].meta.SHA256 == "" {
			sum, err := fileSHA256(vids[i].file)
			if err != nil {
				writeJobErr(w, err)
				return
			}
			vids[i].meta.SHA256 = sum
		}
		videos = append(videos, jobVideo{upload: &vids[i], key: "upload:" + vids[i].meta.SHA256})
	}

	// Drop the known videos.
	running, err := s.cfg.Store.RunningJobKeys(ctx, kind)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	skipped := []jobSkip{}
	skip := func(v jobVideo, reason string) { skipped = append(skipped, jobSkip{Video: v.label(), Reason: reason}) }
	inRequest := map[string]bool{}
	var fresh []jobVideo
	for _, v := range videos {
		// A link without a key is still dropped when sent twice as is.
		dup := v.key
		if dup == "" {
			dup = "url:" + v.url
		}
		if inRequest[dup] {
			skip(v, reasonDouble)
			continue
		}
		inRequest[dup] = true
		if v.key != "" {
			sn, seen, err := s.cfg.Store.LookupSeen(ctx, kind, v.key)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if seen {
				skip(v, seenReason(sn))
				continue
			}
			if running[v.key] {
				skip(v, reasonRunning)
				continue
			}
		}
		fresh = append(fresh, v)
	}
	if len(fresh) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"job": nil, "skipped": skipped})
		return
	}
	if kind == "visual" && len(fresh) < minVisualVideos {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errVisualFewNew, "skipped": skipped})
		return
	}

	// The team and the analyst's profile.
	tpl, err := lib.Team(ctx, teamID)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusConflict, "team "+teamID+" does not exist; restart OpenACE to restore it")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	profile, code, msg := s.jobProfile(ctx, tpl, roleID, req.ProfileID)
	if code != 0 {
		writeError(w, code, msg)
		return
	}

	// The production.
	var newURLs, keys []string
	var newVids []pendingVideo
	for _, v := range fresh {
		if v.upload != nil {
			newVids = append(newVids, *v.upload)
		} else {
			newURLs = append(newURLs, v.url)
		}
		if v.key != "" {
			keys = append(keys, v.key)
		}
	}
	root, err := productionsRoot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "production folder: "+err.Error())
		return
	}
	rels := s.planSourceVideos(ctx, newVids)
	in := pipeline.NewProduction{
		Kind: kind, Title: fmt.Sprintf("%s analysis: %d %s", kind, len(fresh), videoWord(len(fresh))),
		Brief: jobBrief(kind, newURLs, newVids, skipped, name), TeamID: tpl.ID, Language: "id",
		SourceURLs: newURLs, SourceVideos: rels, Roles: map[string]string{roleID: profile}, Root: root,
		Prepare: func(ctx context.Context, p store.Production) error {
			// With the engine's lock held, so a job started since the check
			// above (a second click) has its tasks by now.
			now, err := s.cfg.Store.RunningJobKeys(ctx, kind)
			if err != nil {
				return err
			}
			for _, k := range keys {
				if now[k] {
					return errJobRace
				}
			}
			undo := func() {}
			if len(newVids) > 0 {
				u, err := s.placeSourceVideos(ctx, p, newVids)
				if err != nil {
					return err
				}
				undo = u
			}
			if err := s.cfg.Store.AddJobSources(ctx, p.ID, kind, keys); err != nil {
				undo()
				return err
			}
			dropUploads(newVids)
			return nil
		},
	}
	p, tasks, err := e.NewProduction(ctx, in)
	defer s.flushProductions()
	if err != nil && p.ID == "" {
		writeJobErr(w, err)
		return
	}
	// A scheduling error after the production exists is not the request's
	// fault: its tasks show what happened.
	if p2, err := s.cfg.Store.GetProduction(ctx, p.ID); err == nil {
		p = p2
	}
	if ts, err := s.cfg.Store.ListTasks(ctx, p.ID); err == nil {
		tasks = ts
	}
	pj, err := s.productionWithTasks(ctx, p, tasks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"job":     pj,
		"tasks":   s.tasksJSON(tasks),
		"skipped": skipped,
	})
}

// writeJobErr maps an error starting a job: a lost race is 409, the
// request's fault 400, anything else 500.
func writeJobErr(w http.ResponseWriter, err error) {
	var bad badInput
	switch {
	case errors.Is(err, errJobRace):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &bad), errors.Is(err, pipeline.ErrBadInput):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// jobProfile picks the agent profile of a job's role: the requested one, else
// the role's default, else the team's. A failure comes back as an HTTP code and
// message; success has code 0.
func (s *Server) jobProfile(ctx context.Context, tpl catalog.Team, roleID, requested string) (string, int, string) {
	profile := strings.TrimSpace(requested)
	if profile == "" {
		role, err := s.cfg.Library.Role(ctx, roleID)
		if err != nil && !errors.Is(err, catalog.ErrNotFound) {
			return "", http.StatusInternalServerError, err.Error()
		}
		profile = strings.TrimSpace(role.DefaultProfileID)
	}
	if profile == "" {
		profile = strings.TrimSpace(tpl.Roles[roleID])
	}
	if profile == "" {
		return "", http.StatusBadRequest, errPickProfile
	}
	if _, err := s.cfg.Store.GetProfile(ctx, profile); errors.Is(err, store.ErrNotFound) {
		return "", http.StatusBadRequest, errNoProfile
	} else if err != nil {
		return "", http.StatusInternalServerError, err.Error()
	}
	return profile, 0, ""
}

// videoWord is "video" for one and "videos" otherwise.
func videoWord(n int) string {
	if n == 1 {
		return "video"
	}
	return "videos"
}
