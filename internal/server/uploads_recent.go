package server

import (
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"
)

const (
	recentUploadsDefault = 8
	recentUploadsMax     = 30
	// recentProductions is how many of the newest content productions are
	// looked at for uploads.
	recentProductions = 30
)

// recentUploadJSON is one production's latest hand-off to YouTube and/or
// Drive. A destination that was never used (or is not configured) is null.
type recentUploadJSON struct {
	ProductionID string            `json:"productionId"`
	Title        string            `json:"title"`
	At           time.Time         `json:"at"`
	YouTube      *ytUploadJSON     `json:"youtube"`
	Drive        *driveArchiveJSON `json:"drive"`
}

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/uploads/recent", s.getRecentUploads)
	})
}

// getRecentUploads lists the productions with a YouTube upload or a Drive
// archive, the most recently touched first.
func (s *Server) getRecentUploads(w http.ResponseWriter, r *http.Request) {
	limit := recentUploadsDefault
	if q := r.URL.Query().Get("limit"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, recentUploadsMax)
	}
	ps, err := s.cfg.Store.ListProductions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := []recentUploadJSON{}
	seen := 0
	for _, p := range ps {
		if p.Kind != "content" {
			continue
		}
		if seen++; seen > recentProductions {
			break
		}
		item := recentUploadJSON{ProductionID: p.ID, Title: p.Title}
		ups, err := s.cfg.Store.ListYouTubeUploads(r.Context(), p.ID)
		if err != nil {
			log.Printf("openace: list the YouTube uploads of %s: %v", p.ID, err)
		} else if len(ups) > 0 {
			u := toYTUploadJSON(ups[0])
			item.YouTube, item.At = &u, u.UpdatedAt
		}
		st, found, err := readDriveState(p.Dir)
		if err != nil {
			log.Printf("openace: read drive.json of %s: %v", p.ID, err)
		} else if found {
			d := s.archiveJSON(p, st)
			item.Drive = &d
			at := st.FinishedAt
			if at.IsZero() {
				at = st.StartedAt
			}
			if at.After(item.At) {
				item.At = at
			}
		}
		if item.YouTube != nil || item.Drive != nil {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b recentUploadJSON) int { return b.At.Compare(a.At) })
	writeJSON(w, http.StatusOK, out[:min(limit, len(out))])
}
