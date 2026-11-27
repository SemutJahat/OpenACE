package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"runtime"

	"openace/internal/render"
	"openace/internal/tools/nodeinst"
)

const (
	errNoRender   = "Remotion tidak tersedia di server ini"
	errRenderBusy = "render sedang berjalan atau mengantre; tunggu sampai selesai lalu siapkan ulang"
	errClosing    = "server sedang berhenti"
	// errRenderDuringSetup answers a render asked for while setup runs.
	errRenderDuringSetup = "setup Remotion sedang berjalan; tunggu sampai selesai lalu ulangi render"
	// errRenderDuringNode answers a render asked for while Node installs.
	errRenderDuringNode = "Node sedang dipasang; tunggu sampai selesai lalu ulangi render"
)

func init() {
	apiRoutes = append(apiRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/remotion", s.getRemotion)
		mux.HandleFunc("POST /api/remotion/setup", s.setupRemotion)
	})
}

type remotionJSON struct {
	Node  string   `json:"node"`
	State string   `json:"state"`
	Log   []string `json:"log"`
	// GPUSupported says whether the render.gpu setting does anything here
	// (render.mjs uses the GPU on macOS only).
	GPUSupported bool `json:"gpuSupported"`
}

// settingRenderGPU turns GPU rendering on when its value is "on".
const settingRenderGPU = "render.gpu"

var gpuSupported = runtime.GOOS == "darwin"

// renderGPU reports whether the owner turned GPU rendering on. A failed read
// renders on the CPU, the default.
func (s *Server) renderGPU(ctx context.Context) bool {
	v, err := s.cfg.Store.GetSetting(ctx, settingRenderGPU)
	return err == nil && v == "on"
}

// getRemotion reports the Node version, the setup state and its log.
func (s *Server) getRemotion(w http.ResponseWriter, r *http.Request) {
	m := s.cfg.Render
	if m == nil {
		writeJSON(w, http.StatusOK, remotionJSON{State: "absent", Log: []string{}, GPUSupported: gpuSupported})
		return
	}
	st := m.Status(r.Context())
	writeJSON(w, http.StatusOK, remotionJSON{Node: st.Node, State: st.State, Log: orEmpty(st.Log), GPUSupported: gpuSupported})
}

// setupRemotion starts installing the template's packages and Remotion's
// browser in the background, under the server's context so it outlives the
// request: 202 once started, 409 while one runs or while a render is queued
// or running (setup reinstalls the node_modules it uses), 400 without Node 18+.
func (s *Server) setupRemotion(w http.ResponseWriter, r *http.Request) {
	m := s.cfg.Render
	if m == nil {
		writeError(w, http.StatusBadRequest, errNoRender)
		return
	}
	// Checked first: while Node installs, "no Node" is not the real answer.
	s.setupMu.Lock()
	nodeBusy := s.nodeInstalling || (s.cfg.Node != nil && s.cfg.Node.Status().State == nodeinst.StateInstalling)
	s.setupMu.Unlock()
	if nodeBusy {
		writeError(w, http.StatusConflict, errSetupDuringNode)
		return
	}
	st := m.Status(r.Context())
	if st.Node == "" {
		writeError(w, http.StatusBadRequest, render.ErrNoNode.Error())
		return
	}
	s.setupMu.Lock()
	if s.nodeInstalling {
		s.setupMu.Unlock()
		writeError(w, http.StatusConflict, errSetupDuringNode)
		return
	}
	if s.setupRunning || st.State == "installing" {
		s.setupMu.Unlock()
		writeError(w, http.StatusConflict, render.ErrSetupRunning.Error())
		return
	}
	if s.renderBusy > 0 {
		s.setupMu.Unlock()
		writeError(w, http.StatusConflict, errRenderBusy)
		return
	}
	if !s.beginProcLocked() {
		s.setupMu.Unlock()
		writeError(w, http.StatusServiceUnavailable, errClosing)
		return
	}
	s.setupRunning = true
	s.setupMu.Unlock()
	go func() {
		defer s.procs.Done()
		defer func() {
			s.setupMu.Lock()
			s.setupRunning = false
			s.setupMu.Unlock()
		}()
		if err := m.Setup(s.ctx); err != nil && !errors.Is(err, render.ErrSetupRunning) {
			log.Printf("openace: setup Remotion: %v", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}
