package nodeinst

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeNode = "#!/bin/sh\necho " + Version + "\n"

type entry struct {
	name, body, link string
	mode             int64
}

// tarGz builds a tar.gz of entries; a non-empty link makes a symlink.
func tarGz(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body))}
		switch {
		case e.link != "":
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, e.link, 0
		case strings.HasSuffix(e.name, "/"):
			h.Typeflag, h.Size = tar.TypeDir, 0
		default:
			h.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func goodEntries() []entry {
	top := "node-" + Version + "-darwin-arm64/"
	return []entry{
		{name: top, mode: 0o755},
		{name: top + "bin/", mode: 0o755},
		{name: top + "bin/node", body: fakeNode, mode: 0o755},
		{name: top + "lib/node_modules/npm/bin/npm-cli.js", body: "// npm\n", mode: 0o644},
		{name: top + "bin/npm", link: "../lib/node_modules/npm/bin/npm-cli.js", mode: 0o755},
	}
}

type site struct {
	archive []byte
	sum     string // "" = the archive's
	status  int    // for the archive; 0 = 200
	block   chan struct{}
	entered chan struct{}
}

func (s *site) server(t *testing.T, name string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + Version + "/SHASUMS256.txt":
			sum := s.sum
			if sum == "" {
				h := sha256.Sum256(s.archive)
				sum = hex.EncodeToString(h[:])
			}
			fmt.Fprintf(w, "%s  other.tar.gz\n%s  %s\n", strings.Repeat("0", 64), sum, name)
		case "/" + Version + "/" + name:
			if s.entered != nil {
				close(s.entered)
				s.entered = nil
			}
			if s.block != nil {
				<-s.block
			}
			if s.status != 0 {
				http.Error(w, "boom", s.status)
				return
			}
			_, _ = w.Write(s.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newInstaller(t *testing.T, s *site) (*Installer, string) {
	t.Helper()
	home := t.TempDir()
	in := &Installer{Home: home, GOOS: "darwin", GOARCH: "arm64"}
	name, _ := in.Archive()
	in.BaseURL = s.server(t, name).URL
	return in, home
}

func TestNodeArchiveNames(t *testing.T) {
	for _, c := range []struct{ goos, goarch, want string }{
		{"darwin", "arm64", "node-" + Version + "-darwin-arm64.tar.gz"},
		{"darwin", "amd64", "node-" + Version + "-darwin-x64.tar.gz"},
		{"windows", "amd64", "node-" + Version + "-win-x64.zip"},
		{"windows", "arm64", "node-" + Version + "-win-x64.zip"}, // x64 under emulation: Remotion has no win32 arm64 compositor
	} {
		got, err := (&Installer{GOOS: c.goos, GOARCH: c.goarch}).Archive()
		if err != nil || got != c.want {
			t.Errorf("%s/%s: %q, %v; want %q", c.goos, c.goarch, got, err, c.want)
		}
	}
	if _, err := (&Installer{GOOS: "linux", GOARCH: "386"}).Archive(); !errors.Is(err, ErrUnsupported) {
		t.Errorf("linux/386: %v", err)
	}
}

func TestNodeInstallVerifiesChecksum(t *testing.T) {
	needsSh(t)
	in, home := newInstaller(t, &site{archive: tarGz(t, goodEntries())})
	if st := in.Status(); st.State != StateAbsent || in.NodePath() != "" {
		t.Fatalf("before: %+v", st)
	}
	if err := in.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := in.Status()
	if st.State != StateReady || len(st.Log) == 0 {
		t.Fatalf("after: %+v", st)
	}
	want := filepath.Join(home, "bin", "node", "bin", "node")
	if in.NodePath() != want {
		t.Fatalf("NodePath %q, want %q", in.NodePath(), want)
	}
	if fi, err := os.Stat(want); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("node not executable: %v %v", fi, err)
	}
	if l, err := os.Readlink(filepath.Join(home, "bin", "node", "bin", "npm")); err != nil || l != "../lib/node_modules/npm/bin/npm-cli.js" {
		t.Fatalf("npm link %q %v", l, err)
	}
	if _, err := os.Stat(filepath.Join(home, "bin", "node", "bin", "npm")); err != nil {
		t.Fatalf("npm link dangling: %v", err)
	}
	assertNoLeftovers(t, home)
}

func assertNoLeftovers(t *testing.T, home string) {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Join(home, "bin"))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".node-") {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

func TestNodeInstallRejectsBadChecksum(t *testing.T) {
	in, home := newInstaller(t, &site{archive: tarGz(t, goodEntries()), sum: strings.Repeat("a", 64)})
	err := in.Install(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err %v", err)
	}
	if st := in.Status(); st.State != StateFailed {
		t.Fatalf("state %+v", st)
	}
	if _, err := os.Stat(filepath.Join(home, "bin", "node")); !os.IsNotExist(err) {
		t.Fatalf("node exists: %v", err)
	}
	assertNoLeftovers(t, home)
}

func TestNodeInstallRejectsMissingChecksumLine(t *testing.T) {
	in, _ := newInstaller(t, &site{archive: tarGz(t, goodEntries())})
	in.GOARCH = "amd64" // sums only list the arm64 archive
	err := in.Install(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no checksum") {
		t.Fatalf("err %v", err)
	}
}

func TestNodeInstallRejectsEscapes(t *testing.T) {
	top := "node-" + Version + "-darwin-arm64/"
	for name, bad := range map[string]entry{
		"dotdot":        {name: "../evil", body: "x", mode: 0o644},
		"nested dotdot": {name: top + "../../evil", body: "x", mode: 0o644},
		"absolute":      {name: "/tmp/evil-abs", body: "x", mode: 0o644},
		"abs symlink":   {name: top + "bin/passwd", link: "/etc/passwd", mode: 0o755},
		"rel symlink":   {name: top + "bin/up", link: "../../../../etc/passwd", mode: 0o755},
	} {
		t.Run(name, func(t *testing.T) {
			in, home := newInstaller(t, &site{archive: tarGz(t, append(goodEntries(), bad))})
			if err := in.Install(context.Background()); err == nil {
				t.Fatal("install succeeded")
			}
			if st := in.Status(); st.State != StateFailed {
				t.Fatalf("state %+v", st)
			}
			if _, err := os.Stat(filepath.Join(home, "bin", "node")); !os.IsNotExist(err) {
				t.Fatalf("node exists: %v", err)
			}
			for _, p := range []string{filepath.Join(home, "evil"), filepath.Join(home, "bin", "evil"), "/tmp/evil-abs"} {
				if _, err := os.Lstat(p); !os.IsNotExist(err) {
					t.Fatalf("%s exists: %v", p, err)
				}
			}
			assertNoLeftovers(t, home)
		})
	}
}

// TestNodeExtractRejectsSymlinkChain: x -> ".", then x/y -> "..", then a file
// through y must not land outside the destination.
func TestNodeExtractRejectsSymlinkChain(t *testing.T) {
	needsUnix(t)
	top := "node-" + Version + "-darwin-arm64/"
	chain := []entry{
		{name: top + "x", link: ".", mode: 0o755},
		{name: top + "x/y", link: "..", mode: 0o755},
		{name: top + "y/evil", body: "x", mode: 0o644},
	}
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractTarGz(bytes.NewReader(tarGz(t, chain)), dest); err == nil {
		t.Fatal("tar chain accepted")
	}
	if _, err := os.Lstat(filepath.Join(parent, "evil")); !os.IsNotExist(err) {
		t.Fatalf("file escaped: %v", err)
	}
	// Same chain from a zip (symlink entries carry the target as content).
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range chain {
		h := &zip.FileHeader{Name: e.name}
		h.SetMode(os.FileMode(e.mode))
		if e.link != "" {
			h.SetMode(os.ModeSymlink | 0o755)
		}
		w, _ := zw.CreateHeader(h)
		if e.link != "" {
			_, _ = w.Write([]byte(e.link))
		} else {
			_, _ = w.Write([]byte(e.body))
		}
	}
	_ = zw.Close()
	dest2 := filepath.Join(parent, "dest2")
	if err := os.Mkdir(dest2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractZip(bytes.NewReader(buf.Bytes()), int64(buf.Len()), dest2); err == nil {
		t.Fatal("zip chain accepted")
	}
	if _, err := os.Lstat(filepath.Join(parent, "evil")); !os.IsNotExist(err) {
		t.Fatalf("file escaped via zip: %v", err)
	}
}

// TestNodeExtractCreatesNoEscapingLinks: chains through earlier symlinks are
// refused before any link is created, so nothing in dest points outside it.
func TestNodeExtractCreatesNoEscapingLinks(t *testing.T) {
	needsUnix(t)
	top := "node-" + Version + "-darwin-arm64/"
	for name, chain := range map[string][]entry{
		"dot then dotdot": {
			{name: top + "x", link: ".", mode: 0o755},
			{name: top + "x/y", link: "..", mode: 0o755},
			{name: top + "ok", body: "x", mode: 0o644},
		},
		"nested": {
			{name: top + "a/x", link: "..", mode: 0o755},
			{name: top + "a/x/y", link: "../..", mode: 0o755},
		},
	} {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			dest := filepath.Join(parent, "dest")
			if err := os.Mkdir(dest, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := extractTarGz(bytes.NewReader(tarGz(t, chain)), dest); err == nil {
				t.Fatal("chain accepted")
			}
			realDest, _ := filepath.EvalSymlinks(dest)
			_ = filepath.Walk(dest, func(p string, fi os.FileInfo, err error) error {
				if err != nil || fi.Mode()&os.ModeSymlink == 0 {
					return nil
				}
				r, err := filepath.EvalSymlinks(p)
				if err == nil && r != realDest && !strings.HasPrefix(r, realDest+string(filepath.Separator)) {
					t.Errorf("%s resolves outside dest: %s", p, r)
				}
				return nil
			})
			if _, err := os.Lstat(filepath.Join(dest, "y")); !os.IsNotExist(err) {
				t.Errorf("dest/y exists: %v", err)
			}
		})
	}
}

func TestNodeExtractSkipsGlobalHeaderAndHardLinks(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	top := "node-" + Version + "-darwin-arm64/"
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "abc"}})
	_ = tw.WriteHeader(&tar.Header{Name: top + "a", Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	_ = tw.WriteHeader(&tar.Header{Name: top + "b", Linkname: top + "a", Typeflag: tar.TypeLink})
	_ = tw.WriteHeader(&tar.Header{Name: top + "c", Linkname: "../../etc/passwd", Typeflag: tar.TypeLink})
	_ = tw.Close()
	_ = gz.Close()
	dest := t.TempDir()
	if err := extractTarGz(bytes.NewReader(buf.Bytes()), dest); err == nil {
		t.Fatal("escaping hard link accepted")
	}
	if b, err := os.ReadFile(filepath.Join(dest, "b")); err != nil || string(b) != "x" {
		t.Fatalf("hard link b: %q %v", b, err)
	}
}

func TestNodeInstallZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("node-" + Version + "-win-x64/node.exe")
	_, _ = w.Write([]byte("MZ"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := extractZip(bytes.NewReader(buf.Bytes()), int64(buf.Len()), dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "node.exe")); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	zw = zip.NewWriter(&buf)
	w, _ = zw.Create("../evil")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	if err := extractZip(bytes.NewReader(buf.Bytes()), int64(buf.Len()), t.TempDir()); err == nil {
		t.Fatal("zip escape accepted")
	}
}

func TestNodeInstallKeepsOldOnFailure(t *testing.T) {
	in, home := newInstaller(t, &site{status: 500})
	old := filepath.Join(home, "bin", "node", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := in.Install(context.Background()); err == nil {
		t.Fatal("install succeeded")
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "old" {
		t.Fatalf("old node: %q %v", b, err)
	}
	assertNoLeftovers(t, home)
}

func TestNodeInstallReplacesOld(t *testing.T) {
	needsSh(t)
	in, home := newInstaller(t, &site{archive: tarGz(t, goodEntries())})
	stale := filepath.Join(home, "bin", "node", "stale")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := in.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale file survived: %v", err)
	}
	if in.NodePath() == "" {
		t.Fatal("no node")
	}
	assertNoLeftovers(t, home)
}

func TestNodeInstallSingleFlight(t *testing.T) {
	needsSh(t)
	s := &site{archive: tarGz(t, goodEntries()), block: make(chan struct{}), entered: make(chan struct{})}
	in, _ := newInstaller(t, s)
	entered := s.entered
	done := make(chan error, 1)
	go func() { done <- in.Install(context.Background()) }()
	<-entered
	if st := in.Status(); st.State != StateInstalling {
		t.Fatalf("state %+v", st)
	}
	if err := in.Install(context.Background()); !errors.Is(err, ErrRunning) {
		t.Fatalf("second install: %v", err)
	}
	close(s.block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := in.Status(); st.State != StateReady {
		t.Fatalf("state %+v", st)
	}
}

func TestNodeInstallTooLarge(t *testing.T) {
	old := maxDownload
	maxDownload = 10
	t.Cleanup(func() { maxDownload = old })
	in, _ := newInstaller(t, &site{archive: tarGz(t, goodEntries())})
	err := in.Install(context.Background())
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err %v", err)
	}
}

// TestNodeInstallRealDownload is a manual check against nodejs.org; it runs
// only with NODEINST_REAL=1 and installs into a fresh temp home.
func TestNodeInstallRealDownload(t *testing.T) {
	if os.Getenv("NODEINST_REAL") != "1" {
		t.Skip("set NODEINST_REAL=1 to download the real Node archive")
	}
	home, err := os.MkdirTemp("", "oa-node")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	in := &Installer{Home: home, GOOS: "darwin", GOARCH: "arm64"}
	if err := in.Install(context.Background()); err != nil {
		t.Fatalf("%v\n%v", err, in.Status().Log)
	}
	t.Logf("log: %v", in.Status().Log)
	t.Logf("node: %s", in.NodePath())
	if l, err := os.Readlink(filepath.Join(home, "bin", "node", "bin", "npm")); err != nil {
		t.Fatal(err)
	} else {
		t.Logf("npm -> %s", l)
	}
}

// TestNodeInstallFailedHasReason polls Status while installs fail: a failed
// state must always come with its "failed:" log line.
func TestNodeInstallFailedHasReason(t *testing.T) {
	in, _ := newInstaller(t, &site{archive: tarGz(t, goodEntries()), sum: strings.Repeat("a", 64)})
	stop := make(chan struct{})
	bad := make(chan Status, 1)
	go func() {
		for {
			select {
			case <-stop:
				close(bad)
				return
			default:
			}
			st := in.Status()
			if st.State == StateFailed && (len(st.Log) == 0 || !strings.HasPrefix(st.Log[len(st.Log)-1], "failed:")) {
				select {
				case bad <- st:
				default:
				}
			}
		}
	}()
	for range 200 {
		if err := in.Install(context.Background()); err == nil {
			t.Fatal("install should fail")
		}
	}
	close(stop)
	if st, ok := <-bad; ok {
		t.Fatalf("failed state without its reason: %+v", st)
	}
}
