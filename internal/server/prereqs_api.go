package server

import (
	"errors"
	"log"
	"net/http"
	"path/filepath"

	"openace/internal/tools/fetch"
)

const errNoInstaller = "pemasangan yt-dlp tidak tersedia di server ini"

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/prereqs", s.getPrereqs)
		mux.HandleFunc("POST /api/prereqs/yt-dlp/install", s.installYtDlp)
	})
}

type prereqsJSON struct {
	Ytdlp  ytdlpJSON  `json:"ytdlp"`
	Ffmpeg ffmpegJSON `json:"ffmpeg"`
}

type ytdlpJSON struct {
	Path    string   `json:"path"`
	Version string   `json:"version"`
	Managed bool     `json:"managed"`
	State   string   `json:"state"`
	Log     []string `json:"log"`
}

type ffmpegJSON struct {
	Path   string `json:"path"`
	Source string `json:"source"`
}

// getPrereqs reports the video download tools. yt-dlp is installing while an
// install runs; otherwise ready when any yt-dlp is found (managed or on
// PATH, even after a failed update, whose log still shows), failed when
// none is found and the last install failed, else absent.
func (s *Server) getPrereqs(w http.ResponseWriter, r *http.Request) {
	y := ytdlpJSON{Log: []string{}}
	var f ffmpegJSON
	var st fetch.InstallStatus
	if in := s.cfg.Installer; in != nil {
		st = in.Status()
		y.Log = orEmpty(st.Log)
	}
	if t := s.cfg.Fetch; t != nil {
		y.Path, y.Version, y.Managed = t.YtDlp(r.Context())
		if dir, src := t.FFmpegDir(); dir != "" {
			f = ffmpegJSON{Path: filepath.Join(dir, "ffmpeg"), Source: src}
		}
	}
	s.setupMu.Lock()
	installing := s.ytdlpInstalling
	s.setupMu.Unlock()
	switch {
	case installing || st.State == fetch.StateInstalling:
		y.State = fetch.StateInstalling
	case y.Path != "":
		y.State = fetch.StateReady
	case st.State == fetch.StateFailed:
		y.State = fetch.StateFailed
	default:
		y.State = fetch.StateAbsent
	}
	writeJSON(w, http.StatusOK, prereqsJSON{Ytdlp: y, Ffmpeg: f})
}

// installYtDlp installs or updates the managed yt-dlp in the background,
// under the server's context: 202 once the state reads installing, 409
// while an install runs, 400 on a system without a yt-dlp build. Close
// waits for it.
func (s *Server) installYtDlp(w http.ResponseWriter, r *http.Request) {
	in := s.cfg.Installer
	if in == nil {
		writeError(w, http.StatusBadRequest, errNoInstaller)
		return
	}
	if err := in.Supported(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.setupMu.Lock()
	if s.ytdlpInstalling || in.Status().State == fetch.StateInstalling {
		s.setupMu.Unlock()
		writeError(w, http.StatusConflict, fetch.ErrInstallRunning.Error())
		return
	}
	if !s.beginProcLocked() {
		s.setupMu.Unlock()
		writeError(w, http.StatusServiceUnavailable, errClosing)
		return
	}
	s.ytdlpInstalling = true
	s.setupMu.Unlock()
	go func() {
		defer s.procs.Done()
		defer func() {
			s.setupMu.Lock()
			s.ytdlpInstalling = false
			s.setupMu.Unlock()
		}()
		if err := in.Install(s.ctx); err != nil && !errors.Is(err, fetch.ErrInstallRunning) {
			log.Printf("openace: pasang yt-dlp: %v", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}
