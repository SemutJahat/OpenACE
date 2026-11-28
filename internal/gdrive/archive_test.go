package gdrive

import (
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCollect(t *testing.T) {
	dir := t.TempDir()
	content := map[string]string{
		"renders/video.mp4":                "r-video",
		"renders/contact.png":              "r-contact",
		"renders/notes.txt":                "notes",
		"export/youtube-shorts/video.mp4":  "yt-video",
		"export/youtube-shorts/title.txt":  "title",
		"export/youtube-shorts/files.json": "{}",
		"export/instagram/video.mp4":       "ig-video",
		"export/instagram/caption.txt":     "caption",
		"export/tiktok/sub/x.mp4":          "x",
	}
	for rel, c := range content {
		writeTestFile(t, dir, rel, c)
	}
	if err := os.Symlink(filepath.Join(dir, "renders/video.mp4"), filepath.Join(dir, "export/instagram/link.mp4")); err != nil {
		t.Fatal(err)
	}
	got, err := Collect(dir, []string{"youtube-shorts", "instagram", "facebook", "tiktok"})
	if err != nil {
		t.Fatal(err)
	}
	media := map[string]bool{
		"renders/video.mp4": true, "renders/contact.png": true,
		"export/youtube-shorts/video.mp4": true, "export/instagram/video.mp4": true,
	}
	want := []string{
		"export/instagram/caption.txt", "export/instagram/video.mp4",
		"export/youtube-shorts/files.json", "export/youtube-shorts/title.txt", "export/youtube-shorts/video.mp4",
		"renders/contact.png", "renders/video.mp4",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d files %+v, want %d", len(got), got, len(want))
	}
	for i, f := range got {
		if f.Rel != want[i] {
			t.Errorf("file %d = %s, want %s", i, f.Rel, want[i])
		}
		if f.Media != media[f.Rel] {
			t.Errorf("%s Media = %v", f.Rel, f.Media)
		}
		sum := md5.Sum([]byte(content[f.Rel]))
		if f.MD5 != hex.EncodeToString(sum[:]) || f.Size != int64(len(content[f.Rel])) {
			t.Errorf("%s size/md5 wrong: %+v", f.Rel, f)
		}
	}
}

func TestCollectSymlinkedFolders(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, outside, "video.mp4", "x")
	if err := os.MkdirAll(filepath.Join(dir, "export"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "export/instagram")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "renders")); err != nil {
		t.Fatal(err)
	}
	got, err := Collect(dir, []string{"instagram"})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestFileMD5RejectsNonRegular(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a.mp4", "abc")
	if err := os.Symlink(filepath.Join(dir, "a.mp4"), filepath.Join(dir, "l.mp4")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	size, sum, err := FileMD5(root, "a.mp4")
	if err != nil || size != 3 || sum != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("got %d %s %v", size, sum, err)
	}
	for _, rel := range []string{"l.mp4", "d", "missing"} {
		if _, _, err := FileMD5(root, rel); err == nil {
			t.Errorf("%s: want error", rel)
		}
	}
}

func TestLayoutDedup(t *testing.T) {
	files := []LocalFile{
		{Rel: "export/facebook/video.mp4", MD5: "a", Size: 1},
		{Rel: "export/instagram/caption.txt", MD5: "c", Size: 2},
		{Rel: "export/instagram/video.mp4", MD5: "a", Size: 1},
		{Rel: "renders/video.mp4", MD5: "a", Size: 1},
	}
	got := Layout(files)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Dir != "" || got[0].Name != "video.mp4" || len(got[0].Rels) != 3 {
		t.Errorf("first = %+v", got[0])
	}
	if got[1].Dir != "instagram" || got[1].Name != "caption.txt" || len(got[1].Rels) != 1 {
		t.Errorf("second = %+v", got[1])
	}
}

func TestLayoutNameClash(t *testing.T) {
	files := []LocalFile{
		{Rel: "export/facebook/video.mp4", MD5: "a", Size: 1},
		{Rel: "export/instagram/video.mp4", MD5: "a", Size: 1},
		{Rel: "export/tiktok/video.mp4", MD5: "b", Size: 1},
		{Rel: "renders/video.mp4", MD5: "b", Size: 1},
	}
	got := Layout(files)
	if len(got) != 2 || got[0].Name != "video-2.mp4" || got[1].Name != "video.mp4" {
		t.Fatalf("got %+v", got)
	}
	if got[1].MD5 != "a" || got[0].MD5 != "b" {
		t.Errorf("md5 mapping wrong: %+v", got)
	}
}

func TestFolderName(t *testing.T) {
	d := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	if got := FolderName(d, "  a/b  ", "x"); got != "2026-11-27 a-b" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("é", 150)
	if got := FolderName(d, long, "x"); got != "2026-11-27 "+strings.Repeat("é", 100) {
		t.Errorf("long title not cut: %q", got)
	}
	if got := FolderName(d, "", "id1"); got != "2026-11-27 id1" {
		t.Errorf("got %q", got)
	}
}

func TestFileMD5RejectsSymlinkedParent(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "assets/video.mp4", "abc")
	if err := os.MkdirAll(filepath.Join(dir, "export"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "assets"), filepath.Join(dir, "export/instagram")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "assets"), filepath.Join(dir, "renders")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, rel := range []string{"export/instagram/video.mp4", "renders/video.mp4"} {
		if _, _, err := FileMD5(root, rel); err == nil {
			t.Errorf("%s: want error", rel)
		}
	}
	if _, _, err := FileMD5(root, "assets/video.mp4"); err != nil {
		t.Errorf("real path: %v", err)
	}
}

func TestLayoutEmptyFilesNotMerged(t *testing.T) {
	const empty = "d41d8cd98f00b204e9800998ecf8427e"
	got := Layout([]LocalFile{
		{Rel: "export/instagram/x.txt", MD5: empty},
		{Rel: "export/tiktok/y.txt", MD5: empty},
	})
	if len(got) != 2 || got[0].Dir != "instagram" || got[0].Name != "x.txt" ||
		got[1].Dir != "tiktok" || got[1].Name != "y.txt" {
		t.Fatalf("got %+v", got)
	}
}

func TestCollectEdgeCases(t *testing.T) {
	dir := t.TempDir()
	for rel, c := range map[string]string{
		"renders/X.MP4":                "1",
		"renders/sub/a.mp4":            "2",
		"export/facebook/slide-01.png": "3",
		"export/facebook/a b.txt":      "4",
		"export/facebook/.hidden":      "5",
		"export/facebook/ok.txt":       "6",
	} {
		writeTestFile(t, dir, rel, c)
	}
	got, err := Collect(dir, []string{"facebook"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"export/facebook/ok.txt": false, "export/facebook/slide-01.png": true, "renders/X.MP4": true}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, f := range got {
		m, ok := want[f.Rel]
		if !ok || m != f.Media {
			t.Errorf("unexpected %+v", f)
		}
	}
}

func TestIsMedia(t *testing.T) {
	for _, c := range []struct {
		folder, name string
		want         bool
	}{
		{"renders", "video.mp4", true},
		{"renders", "X.MOV", true},
		{"renders", "contact.png", true},
		{"renders", "a b.jpeg", true}, // renders/ names are not checked further
		{"renders", "notes.txt", false},
		{"instagram", "video.mp4", true},
		{"instagram", "slide-01.png", true},
		{"instagram", "slide-1.png", false},
		{"instagram", "cover.png", false},
		{"instagram", "caption.txt", false},
		{"instagram", ".video.mp4", false},
	} {
		if got := IsMedia(c.folder, c.name); got != c.want {
			t.Errorf("IsMedia(%q, %q) = %v, want %v", c.folder, c.name, got, c.want)
		}
	}
}
