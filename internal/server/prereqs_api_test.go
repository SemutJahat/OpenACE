package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openace/internal/tools/nodeinst"
)

// nodeSite serves a Node release folder whose archive holds a fake node
// script. While block is non-nil the archive waits for it to close.
func nodeSite(t *testing.T, block chan struct{}) *httptest.Server {
	t.Helper()
	needsSh(t)
	top := "node-" + nodeinst.Version + "-darwin-arm64/"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	script := "#!/bin/sh\necho " + nodeinst.Version + "\n"
	for _, h := range []*tar.Header{
		{Name: top + "bin/node", Mode: 0o755, Size: int64(len(script)), Typeflag: tar.TypeReg},
	} {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(script))
	}
	_ = tw.Close()
	_ = gz.Close()
	sum := sha256.Sum256(buf.Bytes())
	name := "node-" + nodeinst.Version + "-darwin-arm64.tar.gz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + nodeinst.Version + "/SHASUMS256.txt":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		case "/" + nodeinst.Version + "/" + name:
			if block != nil {
				<-block
			}
			_, _ = w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPrereqsReportsNode(t *testing.T) {
	block := make(chan struct{})
	site := nodeSite(t, block)
	f := newFakeRender(t, fakeNPM, false)
	f.m.NodeBin = ""
	in := &nodeinst.Installer{Home: f.m.Home, BaseURL: site.URL, GOOS: "darwin", GOARCH: "arm64"}
	f.m.Managed = in.NodePath
	t.Setenv("PATH", t.TempDir()) // no node on PATH
	e := newProdEnv(t, map[string]string{"": sleepScript}, func(c *Config) {
		c.Render, c.Node = f.m, in
	})
	node := func() map[string]any {
		t.Helper()
		code, body := e.do(t, "GET", "/api/prereqs", nil)
		wantCode(t, "prereqs", code, body, 200)
		return decode[map[string]any](t, body)["node"].(map[string]any)
	}
	if n := node(); n["state"] != "absent" || n["path"] != "" || n["managed"] != false || n["wanted"] != nodeinst.Version || n["log"] == nil {
		t.Fatalf("before: %v", n)
	}

	// A render or setup in flight refuses the install.
	e.srv.setupMu.Lock()
	e.srv.renderBusy++
	e.srv.setupMu.Unlock()
	code, body := e.do(t, "POST", "/api/prereqs/node/install", nil)
	wantCode(t, "install during render", code, body, 409)
	if !strings.Contains(string(body), "Node cannot be installed while Remotion setup or a render is running") {
		t.Fatalf("install during render: %s", body)
	}
	e.srv.setupMu.Lock()
	e.srv.renderBusy--
	e.srv.setupMu.Unlock()

	code, body = e.do(t, "POST", "/api/prereqs/node/install", nil)
	wantCode(t, "install", code, body, 202)
	if n := node(); n["state"] != "installing" {
		t.Fatalf("installing: %v", n)
	}
	code, body = e.do(t, "POST", "/api/prereqs/node/install", nil)
	wantCode(t, "install again", code, body, 409)
	if !strings.Contains(string(body), "Node installation is already running") {
		t.Fatalf("install again: %s", body)
	}
	// Setup is refused while Node installs.
	code, body = e.do(t, "POST", "/api/remotion/setup", nil)
	wantCode(t, "setup during node install", code, body, 409)
	close(block)
	waitFor(t, "node ready", func() bool { return node()["state"] == "ready" })
	n := node()
	if n["managed"] != true || n["version"] != nodeinst.Version || n["path"] != in.NodePath() {
		t.Fatalf("after: %v", n)
	}
}

func TestPrereqsNodeWithoutInstaller(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	code, body := e.do(t, "POST", "/api/prereqs/node/install", nil)
	wantCode(t, "no installer", code, body, 503)
	code, body = e.do(t, "GET", "/api/prereqs", nil)
	wantCode(t, "prereqs", code, body, 200)
}

// TestRenderRefusedWhileNodeInstalls: a swap must never delete the node
// folder under a running render, so renders wait out a Node install.
func TestRenderRefusedWhileNodeInstalls(t *testing.T) {
	f := newFakeRender(t, fakeNPM, true)
	e := renderEnv(t, f)
	it := e.roleTask(t, "composer")
	e.srv.setupMu.Lock()
	e.srv.nodeInstalling = true
	e.srv.setupMu.Unlock()
	code, body := e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/a.png"}))
	if code != http.StatusBadRequest || !strings.Contains(body, "Node is being installed") {
		t.Fatalf("render during node install: %d %s", code, body)
	}
	if f.exists("log") {
		t.Fatal("a render ran during the Node install")
	}
	e.srv.setupMu.Lock()
	e.srv.nodeInstalling = false
	e.srv.setupMu.Unlock()
	code, body = e.agentCall(t, "render-still", it.body(map[string]any{"composition": "Main", "out": "renders/a.png"}))
	if code != http.StatusOK {
		t.Fatalf("render after node install: %d %s", code, body)
	}
}
