package server

import (
	"errors"
	"log"
	"net/http"
	"path/filepath"

	"openace/internal/tools/fetch"
	"openace/internal/tools/nodeinst"
)

const errNoInstaller = "yt-dlp installation is not available on this server"

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/prereqs", s.getPrereqs)
		mux.HandleFunc("POST /api/prereqs/yt-dlp/install", s.installYtDlp)
		mux.HandleFunc("POST /api/prereqs/node/install", s.installNode)
	})
}

type prereqsJSON struct {
	Ytdlp  ytdlpJSON  `json:"ytdlp"`
	Ffmpeg ffmpegJSON `json:"ffmpeg"`
	Node   nodeJSON   `json:"node"`
}

// nodeJSON is the Node renders use: its path and version ("" when missing
// or older than 18), whether it is the managed one, the version the managed
// install brings, and the managed install's state and log.
type nodeJSON struct {
	Path    string   `json:"path"`
	Version string   `json:"version"`
	Managed bool     `json:"managed"`
	Wanted  string   `json:"wanted"`
	State   string   `json:"state"`
	Log     []string `json:"log"`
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
			f = ffmpegJSON{Path: filepath.Join(dir, fetch.ExeName("ffmpeg")), Source: src}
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
	writeJSON(w, http.StatusOK, prereqsJSON{Ytdlp: y, Ffmpeg: f, Node: s.nodeStatus(r)})
}

// nodeStatus reports the Node that renders use. The state is the managed
// install's: installing while one runs, failed after a failed one, ready when
// any Node 18+ is found, else absent.
func (s *Server) nodeStatus(r *http.Request) nodeJSON {
	n := nodeJSON{Wanted: nodeinst.Version, Log: []string{}}
	var st nodeinst.Status
	var managedPath string
	if in := s.cfg.Node; in != nil {
		st = in.Status()
		n.Log = orEmpty(st.Log)
		managedPath = in.NodePath()
	}
	if m := s.cfg.Render; m != nil {
		n.Path, n.Version = m.Node(r.Context())
	} else {
		n.Path = managedPath
	}
	n.Managed = n.Path != "" && n.Path == managedPath
	s.setupMu.Lock()
	installing := s.nodeInstalling
	s.setupMu.Unlock()
	switch {
	case installing || st.State == nodeinst.StateInstalling:
		n.State = nodeinst.StateInstalling
	case n.Version != "":
		n.State = nodeinst.StateReady
	case st.State == nodeinst.StateFailed:
		n.State = nodeinst.StateFailed
	default:
		n.State = nodeinst.StateAbsent
	}
	return n
}

const (
	errNoNodeInstaller = "Node installation is not available on this server"
	errNodeBusy        = "Node cannot be installed while Remotion setup or a render is running"
	errSetupDuringNode = "Remotion cannot be set up while Node is being installed; wait until it finishes"
)

// installNode installs or updates the managed Node in the background, under
// the server's context: 202 once the state reads installing, 409 while a
// Node install, a Remotion setup or a render runs, 503 without an
// installer, 400 on a system without a Node build. Close waits for it.
func (s *Server) installNode(w http.ResponseWriter, r *http.Request) {
	in := s.cfg.Node
	if in == nil {
		writeError(w, http.StatusServiceUnavailable, errNoNodeInstaller)
		return
	}
	if _, err := in.Archive(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.setupMu.Lock()
	if s.nodeInstalling || in.Status().State == nodeinst.StateInstalling {
		s.setupMu.Unlock()
		writeError(w, http.StatusConflict, nodeinst.ErrRunning.Error())
		return
	}
	if s.setupRunning || s.renderBusy > 0 || (s.cfg.Render != nil && s.cfg.Render.Busy()) {
		s.setupMu.Unlock()
		writeError(w, http.StatusConflict, errNodeBusy)
		return
	}
	if !s.beginProcLocked() {
		s.setupMu.Unlock()
		writeError(w, http.StatusServiceUnavailable, errClosing)
		return
	}
	s.nodeInstalling = true
	s.setupMu.Unlock()
	go func() {
		defer s.procs.Done()
		defer func() {
			s.setupMu.Lock()
			s.nodeInstalling = false
			s.setupMu.Unlock()
		}()
		if err := in.Install(s.ctx); err != nil && !errors.Is(err, nodeinst.ErrRunning) {
			log.Printf("openace: install Node: %v", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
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
			log.Printf("openace: install yt-dlp: %v", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}
