package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"openace/internal/store"
)

func init() {
	agentTools["asset-list"] = (*Server).agentAssetList
	agentTools["asset-search"] = (*Server).agentAssetSearch
	agentTools["asset-show"] = (*Server).agentAssetShow
	agentTools["asset-use"] = (*Server).agentAssetUse
	agentTools["asset-save"] = (*Server).agentAssetSave
}

type agentAssetJSON struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Version     int      `json:"version"`
	Status      string   `json:"status"`
}

// assetAgent answers 503 while there is no asset folder, then checks b's
// session; changing is true for actions that write.
func (s *Server) assetAgent(w http.ResponseWriter, r *http.Request, b agentBody, changing bool) (store.Task, bool) {
	if s.assetsOr503(w) == nil {
		return store.Task{}, false
	}
	t, err := s.agentTask(r.Context(), b, changing)
	if err != nil {
		s.agentDone(w, err, nil)
		return store.Task{}, false
	}
	return t, true
}

// agentAssetQuery answers asset-list and asset-search: the active assets of
// a kind, matching the query when there is one.
func (s *Server) agentAssetQuery(w http.ResponseWriter, r *http.Request, b agentBody) {
	if _, ok := s.assetAgent(w, r, b, false); !ok {
		return
	}
	var req struct {
		Kind  string `json:"kind"`
		Query string `json:"query"`
	}
	if err := json.Unmarshal(b.Raw, &req); err != nil {
		s.agentDone(w, badInput{"isi permintaan tidak valid"}, nil)
		return
	}
	list, err := s.cfg.Store.ListAssets(r.Context(), store.AssetFilter{Kind: req.Kind, Status: "active", Query: req.Query})
	out := make([]agentAssetJSON, 0, len(list))
	for _, a := range list {
		if a.Tags == nil {
			a.Tags = []string{}
		}
		out = append(out, agentAssetJSON{a.ID, a.Kind, a.Name, a.Description, a.Tags, a.Version, a.Status})
	}
	s.agentDone(w, err, out)
}

func (s *Server) agentAssetList(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.agentAssetQuery(w, r, b)
}

func (s *Server) agentAssetSearch(w http.ResponseWriter, r *http.Request, b agentBody) {
	s.agentAssetQuery(w, r, b)
}

// agentAssetShow answers asset-show: an active asset with its latest
// version and file names.
func (s *Server) agentAssetShow(w http.ResponseWriter, r *http.Request, b agentBody) {
	if _, ok := s.assetAgent(w, r, b, false); !ok {
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b.Raw, &req); err != nil {
		s.agentDone(w, badInput{"isi permintaan tidak valid"}, nil)
		return
	}
	a, err := s.activeAsset(r.Context(), req.ID)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	v, err := s.cfg.Store.GetAssetVersion(r.Context(), a.ID, a.Version)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.agentDone(w, nil, map[string]any{"asset": toAssetJSON(a), "version": toVersionJSON(v)})
}

// agentAssetUse answers asset-use: copy a version (0: the latest) into the
// production, lock it, and say where it is.
func (s *Server) agentAssetUse(w http.ResponseWriter, r *http.Request, b agentBody) {
	if s.assetsOr503(w) == nil {
		return
	}
	var req struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(b.Raw, &req); err != nil || req.Version < 0 {
		s.agentDone(w, badInput{"isi permintaan tidak valid"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, "asset use")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	dir, err := s.useAsset(r.Context(), p, req.ID, req.Version)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.agentDone(w, nil, map[string]string{"dir": dir})
}

// agentAssetSave answers asset-save: a draft asset from files of the
// production. The role needs the character-sheet or visual-style skill.
func (s *Server) agentAssetSave(w http.ResponseWriter, r *http.Request, b agentBody) {
	st := s.assetsOr503(w)
	if st == nil {
		return
	}
	var req struct {
		Kind        string   `json:"kind"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Tags        tagList  `json:"tags"`
		Files       []string `json:"files"`
	}
	if err := json.Unmarshal(b.Raw, &req); err != nil {
		s.agentDone(w, badInput{"isi permintaan tidak valid"}, nil)
		return
	}
	_, p, err := s.agentToolTask(r.Context(), b, "asset save", "character-sheet", "visual-style")
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	tags := []string(req.Tags)
	if tags == nil {
		tags = []string{}
	}
	a, err := s.assetFromProduction(r.Context(), st, p, store.Asset{Kind: req.Kind, Name: strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description), Tags: tags, Status: "draft"}, req.Files)
	if err != nil {
		s.agentDone(w, err, nil)
		return
	}
	s.agentDone(w, nil, map[string]any{"id": a.ID, "version": a.Version})
}
