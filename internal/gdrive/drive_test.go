package gdrive

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDrive struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	data []byte

	startMethod, startPath string
	startMeta              map[string]any
	startQuery             string
	startCT                string
	ranges                 []string // Content-Range of every PUT
	puts                   int
	failPut                int // 1-based PUT number answered with 503 (0 = none)
	rejectToken            string
	tokens                 []string
	startStatus            int
	startBody              string
	name                   string
	chunkStatus            int
	chunkBody              string
}

func newFake(t *testing.T) (*fakeDrive, *Client) {
	f := &fakeDrive{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f, &Client{EP: Endpoints{API: f.srv.URL + "/api", Upload: f.srv.URL + "/upload"}, Sleep: func(time.Duration) {}}
}

func (f *fakeDrive) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = append(f.tokens, r.Header.Get("Authorization"))
	if f.rejectToken != "" && r.Header.Get("Authorization") == "Bearer "+f.rejectToken {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Invalid Credentials","errors":[{"reason":"authError"}]}}`)
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/upload/files"):
		f.startMethod, f.startPath, f.startQuery = r.Method, r.URL.Path, r.URL.RawQuery
		f.startCT = r.Header.Get("X-Upload-Content-Type")
		b, _ := io.ReadAll(r.Body)
		f.startMeta = map[string]any{}
		_ = json.Unmarshal(b, &f.startMeta)
		if n, ok := f.startMeta["name"].(string); ok {
			f.name = n
		}
		if f.startStatus != 0 {
			w.WriteHeader(f.startStatus)
			io.WriteString(w, f.startBody)
			return
		}
		w.Header().Set("Location", f.srv.URL+"/session/1")
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(r.URL.Path, "/session/"):
		cr := r.Header.Get("Content-Range")
		f.ranges = append(f.ranges, cr)
		f.puts++
		var total int
		if strings.HasPrefix(cr, "bytes */") {
			fmt.Sscanf(cr, "bytes */%d", &total)
			f.answer(w, total)
			return
		}
		var a, b int
		fmt.Sscanf(cr, "bytes %d-%d/%d", &a, &b, &total)
		body, _ := io.ReadAll(r.Body)
		if f.chunkStatus != 0 {
			w.WriteHeader(f.chunkStatus)
			io.WriteString(w, f.chunkBody)
			return
		}
		if f.puts == f.failPut {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if a != len(f.data) || len(body) != b-a+1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.data = append(f.data, body...)
		f.answer(w, total)
	case strings.HasPrefix(r.URL.Path, "/api/files/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/files/")
		if id == "gone" {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"message":"File not found: gone.","errors":[{"reason":"notFound"}]}}`)
			return
		}
		io.WriteString(w, `{"id":"`+id+`","name":"n","size":"42","md5Checksum":"abc","trashed":true,"webViewLink":"https://drive/x"}`)
	case r.URL.Path == "/api/files" && r.Method == http.MethodPost:
		b, _ := io.ReadAll(r.Body)
		f.startMeta = map[string]any{}
		_ = json.Unmarshal(b, &f.startMeta)
		f.startQuery = r.URL.RawQuery
		io.WriteString(w, `{"id":"fold1","name":"Archive","webViewLink":"https://drive/folder"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeDrive) answer(w http.ResponseWriter, total int) {
	if len(f.data) >= total {
		sum := md5.Sum(f.data)
		fmt.Fprintf(w, `{"id":"f1","name":%q,"size":"%d","md5Checksum":%q}`, f.name, len(f.data), hex.EncodeToString(sum[:]))
		return
	}
	if len(f.data) > 0 {
		w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(f.data)-1))
	}
	w.WriteHeader(308)
}

func tok(s string) TokenFunc { return func(context.Context) (string, error) { return s, nil } }

func writeFile(t *testing.T, name string, n int) (string, []byte) {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(i * 7)
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p, data
}

func TestCreateFolder(t *testing.T) {
	f, c := newFake(t)
	got, err := c.CreateFolder(context.Background(), tok("a"), "Archive", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "fold1" || got.Link != "https://drive/folder" {
		t.Fatalf("got %+v", got)
	}
	if f.startMeta["mimeType"] != "application/vnd.google-apps.folder" || f.startMeta["name"] != "Archive" {
		t.Fatalf("meta %v", f.startMeta)
	}
	if p, _ := f.startMeta["parents"].([]any); len(p) != 1 || p[0] != "p1" {
		t.Fatalf("parents %v", f.startMeta["parents"])
	}
	if !strings.Contains(f.startQuery, "fields=") {
		t.Fatalf("query %q", f.startQuery)
	}
	if _, err := c.CreateFolder(context.Background(), tok("a"), "Archive", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.startMeta["parents"]; ok {
		t.Fatalf("parents sent for top level: %v", f.startMeta)
	}
}

func TestGetFile(t *testing.T) {
	_, c := newFake(t)
	got, err := c.GetFile(context.Background(), tok("a"), "x1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "x1" || got.Size != 42 || got.MD5 != "abc" || !got.Trashed || got.Link != "https://drive/x" {
		t.Fatalf("got %+v", got)
	}
}

func TestGetFileNotFound(t *testing.T) {
	_, c := newFake(t)
	_, err := c.GetFile(context.Background(), tok("a"), "gone")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestUploadChunksAndProgress(t *testing.T) {
	old := ChunkSize
	ChunkSize = 256 << 10
	defer func() { ChunkSize = old }()
	f, c := newFake(t)
	total := 600 << 10
	p, data := writeFile(t, "clip.mp4", total)
	var last [2]int64
	file, err := c.Upload(context.Background(), tok("a"), p, "clip.mp4", "p1", "", func(s, t int64) { last = [2]int64{s, t} })
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum(data)
	if file.MD5 != hex.EncodeToString(sum[:]) || file.Size != int64(total) || file.ID != "f1" {
		t.Fatalf("file %+v", file)
	}
	want := []string{
		fmt.Sprintf("bytes 0-%d/%d", 256<<10-1, total),
		fmt.Sprintf("bytes %d-%d/%d", 256<<10, 512<<10-1, total),
		fmt.Sprintf("bytes %d-%d/%d", 512<<10, total-1, total),
	}
	if strings.Join(f.ranges, "|") != strings.Join(want, "|") {
		t.Fatalf("ranges %v want %v", f.ranges, want)
	}
	if last != [2]int64{int64(total), int64(total)} {
		t.Fatalf("progress %v", last)
	}
	if f.startMethod != http.MethodPost || f.startPath != "/upload/files" || f.startCT != "video/mp4" {
		t.Fatalf("start %s %s %s", f.startMethod, f.startPath, f.startCT)
	}
	if ps, _ := f.startMeta["parents"].([]any); len(ps) != 1 || ps[0] != "p1" || f.startMeta["name"] != "clip.mp4" {
		t.Fatalf("meta %v", f.startMeta)
	}
	if !strings.Contains(f.startQuery, "uploadType=resumable") || !strings.Contains(f.startQuery, "fields=") {
		t.Fatalf("query %q", f.startQuery)
	}
}

func TestUploadReplace(t *testing.T) {
	f, c := newFake(t)
	p, _ := writeFile(t, "a.bin", 1000)
	if _, err := c.Upload(context.Background(), tok("a"), p, "a.bin", "p1", "f9", nil); err != nil {
		t.Fatal(err)
	}
	if f.startMethod != http.MethodPatch || f.startPath != "/upload/files/f9" {
		t.Fatalf("start %s %s", f.startMethod, f.startPath)
	}
	if _, ok := f.startMeta["parents"]; ok {
		t.Fatalf("parents sent on replace: %v", f.startMeta)
	}
	if f.startCT != "application/octet-stream" {
		t.Fatalf("content type %q", f.startCT)
	}
}

func TestUploadRetries5xx(t *testing.T) {
	f, c := newFake(t)
	f.failPut = 1
	var slept []time.Duration
	c.Sleep = func(d time.Duration) { slept = append(slept, d) }
	p, data := writeFile(t, "a.mp4", 5000)
	file, err := c.Upload(context.Background(), tok("a"), p, "a.mp4", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(slept) != 1 || slept[0] != RetryDelays[0] {
		t.Fatalf("slept %v", slept)
	}
	if len(f.ranges) != 3 || f.ranges[1] != "bytes */5000" {
		t.Fatalf("ranges %v", f.ranges)
	}
	if file.Size != int64(len(data)) {
		t.Fatalf("file %+v", file)
	}
}

func TestUploadQuota(t *testing.T) {
	f, c := newFake(t)
	f.startStatus = 403
	f.startBody = `{"error":{"errors":[{"reason":"storageQuotaExceeded"}],"message":"The user's Drive storage quota has been exceeded."}}`
	p, _ := writeFile(t, "a.mp4", 100)
	_, err := c.Upload(context.Background(), tok("secret-token"), p, "a.mp4", "", "", nil)
	if !errors.Is(err, ErrQuota) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("token leaked: %v", err)
	}
}

func TestUpload401Refresh(t *testing.T) {
	f, c := newFake(t)
	f.rejectToken = "t1"
	calls := 0
	tf := func(context.Context) (string, error) {
		calls++
		return fmt.Sprintf("t%d", calls), nil
	}
	p, _ := writeFile(t, "a.mp4", 100)
	if _, err := c.Upload(context.Background(), tf, p, "a.mp4", "", "", nil); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("tok called %d times", calls)
	}
}

func TestCreateFolder401Refresh(t *testing.T) {
	f, c := newFake(t)
	f.rejectToken = "t1"
	calls := 0
	tf := func(context.Context) (string, error) {
		calls++
		return fmt.Sprintf("t%d", calls), nil
	}
	if _, err := c.CreateFolder(context.Background(), tf, "x", ""); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("tok called %d times", calls)
	}
}

func TestUploadEmptyFile(t *testing.T) {
	f, c := newFake(t)
	p, _ := writeFile(t, "empty.txt", 0)
	var last [2]int64
	file, err := c.Upload(context.Background(), tok("a"), p, "empty.txt", "p1", "", func(s, t int64) { last = [2]int64{s, t} })
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum(nil)
	if file.Size != 0 || file.MD5 != hex.EncodeToString(sum[:]) || file.ID != "f1" {
		t.Fatalf("file %+v", file)
	}
	if len(f.ranges) != 1 || f.ranges[0] != "bytes */0" {
		t.Fatalf("ranges %v", f.ranges)
	}
	if last != [2]int64{0, 0} {
		t.Fatalf("progress %v", last)
	}
}

func TestUploadQuotaOnChunk(t *testing.T) {
	f, c := newFake(t)
	f.chunkStatus = 403
	f.chunkBody = `{"error":{"errors":[{"reason":"storageQuotaExceeded"}],"message":"quota exceeded for secret-token"}}`
	p, _ := writeFile(t, "a.mp4", 100)
	_, err := c.Upload(context.Background(), tok("secret-token"), p, "a.mp4", "", "", nil)
	if !errors.Is(err, ErrQuota) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("token leaked: %v", err)
	}
}
