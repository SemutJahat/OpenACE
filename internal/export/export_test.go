package export

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParsePostYouTube(t *testing.T) {
	mk := func(title, desc string, tags []string) []byte {
		b, _ := json.Marshal(map[string]any{"title": title, "description": desc, "tags": tags})
		return b
	}
	cases := []struct {
		name string
		data []byte
		want string // substring of error, "" = ok
	}{
		{"title 100 ok", mk(strings.Repeat("é", 100), "d", nil), ""},
		{"title 101", mk(strings.Repeat("é", 101), "d", nil), "title"},
		{"title empty", mk("", "d", nil), "title"},
		{"title angle", mk("a<b", "d", nil), "title"},
		{"desc angle", mk("a", "x>y", nil), "description"},
		{"desc 5000 ok", mk("a", strings.Repeat("x", 5000), nil), ""},
		{"desc 5001", mk("a", strings.Repeat("x", 5001), nil), "description"},
		{"tag comma", mk("a", "d", []string{"a,b"}), "tags"},
		{"tag empty", mk("a", "d", []string{""}), "tags"},
		{"tag 101", mk("a", "d", []string{strings.Repeat("x", 101)}), "tags"},
		// 5 tags of 99 = 495 + 4 separators = 499 ok; 5x100 = 500 + 4 = 504 fails
		{"tags total ok", mk("a", "d", []string{strings.Repeat("a", 99), strings.Repeat("b", 99), strings.Repeat("c", 99), strings.Repeat("d", 99), strings.Repeat("e", 99)}), ""},
		{"tags total 501", mk("a", "d", []string{strings.Repeat("a", 100), strings.Repeat("b", 100), strings.Repeat("c", 100), strings.Repeat("d", 100), strings.Repeat("e", 97)}), "tags"},
		{"unknown field", []byte(`{"title":"a","description":"","tags":[],"caption":"x"}`), "caption"},
		{"bad json", []byte(`{`), "post.json is invalid"},
		{"too big", []byte(`{"title":"a","description":"` + strings.Repeat("x", 70000) + `"}`), "64"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParsePost("youtube-shorts", c.data)
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected: %v", err)
				}
				return
			}
			if err == nil || !errors.Is(err, ErrInvalidPost) || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "post.json is invalid: ") {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
	if _, err := ParsePost("youtube-shorts", mk(strings.Repeat("x", 101), "", nil)); err == nil || !strings.Contains(err.Error(), "title is longer than 100 characters") {
		t.Fatalf("message: %v", err)
	}
}

func TestParsePostCaption(t *testing.T) {
	tags := func(n int) []string {
		var s []string
		for i := 0; i < n; i++ {
			s = append(s, "t")
		}
		return s
	}
	mk := func(caption string, h []string) []byte {
		b, _ := json.Marshal(map[string]any{"caption": caption, "hashtags": h})
		return b
	}
	cases := []struct {
		name, platform string
		data           []byte
		want           string
	}{
		{"ig 30 ok", "instagram", mk("c", tags(30)), ""},
		{"ig 31", "instagram", mk("c", tags(31)), "hashtags"},
		{"tiktok 31 ok", "tiktok", mk("c", tags(31)), ""},
		// "c" + "\n\n" + "#a" -> caption of n runes plus 4 = total
		{"2200 ok", "tiktok", mk(strings.Repeat("x", 2200-4), []string{"a"}), ""},
		{"2201", "tiktok", mk(strings.Repeat("x", 2201-4), []string{"a"}), "2200"},
		{"no hashtags 2200 ok", "facebook", mk(strings.Repeat("x", 2200), nil), ""},
		{"no hashtags 2201", "facebook", mk(strings.Repeat("x", 2201), nil), "2200"},
		{"hash x", "instagram", mk("c", []string{"#x"}), "hashtags"},
		{"hash space", "instagram", mk("c", []string{"a b"}), "hashtags"},
		{"hash comma", "instagram", mk("c", []string{"a,b"}), "hashtags"},
		{"hash empty", "instagram", mk("c", []string{""}), "hashtags"},
		{"hash 101", "instagram", mk("c", []string{strings.Repeat("x", 101)}), "hashtags"},
		{"caption empty", "instagram", mk("", nil), "caption"},
		{"caption blank", "instagram", mk("  \n", nil), "caption"},
		{"unknown", "instagram", []byte(`{"caption":"c","title":"x"}`), "title"},
		{"unknown platform", "myspace", mk("c", nil), "platform"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParsePost(c.platform, c.data)
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected: %v", err)
				}
				return
			}
			if err == nil || !errors.Is(err, ErrInvalidPost) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestSRT(t *testing.T) {
	al := func(ws ...[3]any) []byte {
		var words []map[string]any
		for _, w := range ws {
			words = append(words, map[string]any{"text": w[0], "start": w[1], "end": w[2]})
		}
		b, _ := json.Marshal(map[string]any{"words": words})
		return b
	}
	t.Run("tight three", func(t *testing.T) {
		out, err := SRT(al([3]any{"a", 0.0, 0.3}, [3]any{"b", 0.3, 0.6}, [3]any{"c", 0.6, 0.9}))
		if err != nil {
			t.Fatal(err)
		}
		want := "1\n00:00:00,000 --> 00:00:00,900\na b c\n"
		if string(out) != want {
			t.Fatalf("got %q want %q", out, want)
		}
	})
	t.Run("gap splits", func(t *testing.T) {
		out, _ := SRT(al([3]any{"a", 0.0, 0.3}, [3]any{"b", 1.0, 1.3}))
		want := "1\n00:00:00,000 --> 00:00:00,300\na\n\n2\n00:00:01,000 --> 00:00:01,300\nb\n"
		if string(out) != want {
			t.Fatalf("got %q", out)
		}
	})
	t.Run("gap 0.6 keeps", func(t *testing.T) {
		out, _ := SRT(al([3]any{"a", 0.0, 0.3}, [3]any{"b", 0.9, 1.2}))
		if strings.Count(string(out), "-->") != 1 {
			t.Fatalf("got %q", out)
		}
	})
	t.Run("42 runes", func(t *testing.T) {
		w1 := strings.Repeat("é", 21)
		w2 := strings.Repeat("x", 20) // 21+1+20 = 42 fits
		w3 := "y"                     // would be 44
		out, _ := SRT(al([3]any{w1, 0.0, 0.2}, [3]any{w2, 0.2, 0.4}, [3]any{w3, 0.4, 0.5}))
		if strings.Count(string(out), "-->") != 2 || !strings.Contains(string(out), w1+" "+w2+"\n") {
			t.Fatalf("got %q", out)
		}
	})
	t.Run("3 seconds", func(t *testing.T) {
		out, _ := SRT(al([3]any{"a", 0.0, 1.5}, [3]any{"b", 1.5, 3.0}, [3]any{"c", 3.0, 3.1}))
		s := string(out)
		if strings.Count(s, "-->") != 2 || !strings.Contains(s, "00:00:00,000 --> 00:00:03,000\na b\n") {
			t.Fatalf("got %q", s)
		}
	})
	t.Run("exact 3.0s and 0.6s gap keep", func(t *testing.T) {
		out, _ := SRT(al([3]any{"a", 0.7, 1.2}, [3]any{"b", 1.8, 3.7}))
		if strings.Count(string(out), "-->") != 1 || !strings.Contains(string(out), "00:00:00,700 --> 00:00:03,700") {
			t.Fatalf("got %q", out)
		}
	})
	t.Run("hours format", func(t *testing.T) {
		out, _ := SRT(al([3]any{"a", 3661.5, 3662.25}))
		if !strings.Contains(string(out), "01:01:01,500 --> 01:01:02,250") {
			t.Fatalf("got %q", out)
		}
	})
	for name, data := range map[string][]byte{
		"end<start": al([3]any{"a", 1.0, 0.5}),
		"negative":  al([3]any{"a", -1.0, 0.5}),
		"badjson":   []byte("nope"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := SRT(data); !errors.Is(err, ErrBadAlignment) || !strings.Contains(err.Error(), "invalid alignment") {
				t.Fatalf("err = %v", err)
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		out, err := SRT([]byte(`{"words":[]}`))
		if err != nil || len(out) != 0 {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})
}

// --- Pack ---

type fixture struct {
	dir     string
	root    *os.Root
	src     string
	video   string
	slides  []string
	align   []byte
	now     time.Time
	postRaw []byte
}

func newFixture(t *testing.T, nslides int) *fixture {
	t.Helper()
	f := &fixture{dir: t.TempDir(), src: t.TempDir(), now: time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)}
	r, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	f.root = r
	f.video = filepath.Join(f.src, "video.mp4")
	os.WriteFile(f.video, []byte("VIDEO!"), 0o644)
	for i := 0; i < nslides; i++ {
		p := filepath.Join(f.src, "s"+string(rune('a'+i))+".png")
		os.WriteFile(p, []byte{byte('0' + i), 'p', 'n', 'g'}, 0o644)
		f.slides = append(f.slides, p)
	}
	f.align = []byte(`{"words":[{"text":"a","start":0,"end":0.3},{"text":"b","start":0.3,"end":0.6},{"text":"c","start":0.6,"end":0.9}]}`)
	f.postRaw = []byte(`{"title":"t"}`)
	os.WriteFile(filepath.Join(f.dir, "post.json"), f.postRaw, 0o644)
	return f
}

func (f *fixture) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

func (f *fixture) names(t *testing.T) []string {
	es, _ := os.ReadDir(f.dir)
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	return n
}

func TestPackYouTube(t *testing.T) {
	f := newFixture(t, 0)
	post := Post{Title: "Judul", Description: "Desk", Tags: []string{"a", "b"}}
	m, err := Pack(f.root, "youtube-shorts", post, Media{Video: f.video, VideoSeconds: 22, Alignment: f.align}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.names(t), ","); got != "description.txt,files.json,post.json,subtitles.srt,tags.txt,title.txt,video.mp4" {
		t.Fatalf("files: %s", got)
	}
	if f.read(t, "title.txt") != "Judul" || f.read(t, "description.txt") != "Desk" || f.read(t, "tags.txt") != "a, b" || f.read(t, "video.mp4") != "VIDEO!" {
		t.Fatal("content mismatch")
	}
	if !strings.Contains(f.read(t, "subtitles.srt"), "00:00:00,000 --> 00:00:00,900") {
		t.Fatal("srt")
	}
	if m.Platform != "youtube-shorts" || m.Seconds != 22 || !m.SRT || !m.PackedAt.Equal(f.now) {
		t.Fatalf("manifest %+v", m)
	}
	var names []string
	for _, fi := range m.Files {
		names = append(names, fi.Name)
		if fi.Name == "video.mp4" && fi.Bytes != 6 {
			t.Fatalf("bytes %d", fi.Bytes)
		}
		if fi.Name == "files.json" {
			t.Fatal("files.json listed")
		}
	}
	if strings.Join(names, ",") != "description.txt,post.json,subtitles.srt,tags.txt,title.txt,video.mp4" {
		t.Fatalf("manifest files %v", names)
	}
	var disk map[string]any
	if err := json.Unmarshal([]byte(f.read(t, "files.json")), &disk); err != nil {
		t.Fatal(err)
	}
	if disk["platform"] != "youtube-shorts" || disk["seconds"] != 22.0 || disk["srt"] != true || disk["packedAt"] != "2026-11-22T10:00:00Z" {
		t.Fatalf("files.json %v", disk)
	}
	if fl := disk["files"].([]any); len(fl) != 6 || fl[0].(map[string]any)["name"] != "description.txt" {
		t.Fatalf("files.json files %v", fl)
	}
}

func TestPackYouTubeNoAlignment(t *testing.T) {
	f := newFixture(t, 0)
	m, err := Pack(f.root, "youtube-shorts", Post{Title: "J"}, Media{Video: f.video, VideoSeconds: 5}, f.now)
	if err != nil || m.SRT {
		t.Fatalf("m=%+v err=%v", m, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "subtitles.srt")); err == nil {
		t.Fatal("srt should not exist")
	}
}

func TestPackCarousel(t *testing.T) {
	f := newFixture(t, 3)
	m, err := Pack(f.root, "instagram", Post{Caption: "caption", Hashtags: []string{"a", "b"}}, Media{Slides: f.slides}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.names(t), ","); got != "caption.txt,files.json,post.json,slide-01.png,slide-02.png,slide-03.png" {
		t.Fatalf("files: %s", got)
	}
	if f.read(t, "caption.txt") != "caption\n\n#a #b" {
		t.Fatalf("caption %q", f.read(t, "caption.txt"))
	}
	if f.read(t, "slide-02.png") != "1png" {
		t.Fatal("slide order")
	}
	if m.Seconds != 0 || m.SRT {
		t.Fatalf("%+v", m)
	}
	if strings.Contains(f.read(t, "files.json"), "seconds") {
		t.Fatal("seconds must be omitted")
	}
}

func TestPackRemovesStale(t *testing.T) {
	f := newFixture(t, 3)
	p := Post{Caption: "c"}
	if _, err := Pack(f.root, "tiktok", p, Media{Slides: f.slides}, f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(f.root, "tiktok", p, Media{Slides: f.slides[:2]}, f.now); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.names(t), ","); got != "caption.txt,files.json,post.json,slide-01.png,slide-02.png" {
		t.Fatalf("files: %s", got)
	}
	if f.read(t, "post.json") != string(f.postRaw) {
		t.Fatal("post.json changed")
	}
}

func TestPackTooLong(t *testing.T) {
	f := newFixture(t, 0)
	os.WriteFile(filepath.Join(f.dir, "old.txt"), []byte("old"), 0o644)
	_, err := Pack(f.root, "facebook", Post{Caption: "c"}, Media{Video: f.video, VideoSeconds: 91}, f.now)
	if !errors.Is(err, ErrTooLong) || err.Error() != "video 91 seconds exceeds the facebook limit of 90 seconds" {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(f.names(t), ","); got != "old.txt,post.json" {
		t.Fatalf("folder changed: %s", got)
	}
	// exactly at the limit is fine
	if _, err := Pack(f.root, "facebook", Post{Caption: "c"}, Media{Video: f.video, VideoSeconds: 90}, f.now); err != nil {
		t.Fatal(err)
	}
}

func TestPackRefusesSymlink(t *testing.T) {
	f := newFixture(t, 0)
	target := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(target, []byte("secret"), 0o644)
	if err := os.Symlink(target, filepath.Join(f.dir, "x")); err != nil {
		t.Skip(err)
	}
	os.WriteFile(filepath.Join(f.dir, "keep.txt"), []byte("k"), 0o644)
	_, err := Pack(f.root, "youtube-shorts", Post{Title: "J"}, Media{Video: f.video, VideoSeconds: 1}, f.now)
	if err == nil || !strings.Contains(err.Error(), "the package folder contains x, which is not a regular file") || !errors.Is(err, ErrNotRegular) {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "secret" {
		t.Fatal("target touched")
	}
	if _, e := os.Stat(filepath.Join(f.dir, "keep.txt")); e != nil {
		t.Fatal("folder modified before refusal")
	}
	// subfolder too
	os.Remove(filepath.Join(f.dir, "x"))
	os.Mkdir(filepath.Join(f.dir, "sub"), 0o755)
	if _, err := Pack(f.root, "youtube-shorts", Post{Title: "J"}, Media{Video: f.video, VideoSeconds: 1}, f.now); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("subfolder err = %v", err)
	}
}

func TestPackYouTubeNeedsVideo(t *testing.T) {
	f := newFixture(t, 2)
	_, err := Pack(f.root, "youtube-shorts", Post{Title: "J"}, Media{Slides: f.slides}, f.now)
	if !errors.Is(err, ErrNeedVideo) || err.Error() != "the youtube-shorts package needs a video" {
		t.Fatalf("err = %v", err)
	}
}

func TestPackNoMediaAndTooManySlides(t *testing.T) {
	f := newFixture(t, 0)
	if _, err := Pack(f.root, "tiktok", Post{Caption: "c"}, Media{}, f.now); !errors.Is(err, ErrNoMedia) || err.Error() != "no video or slides to pack" {
		t.Fatalf("err = %v", err)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = f.video
	}
	if _, err := Pack(f.root, "tiktok", Post{Caption: "c"}, Media{Slides: many}, f.now); !errors.Is(err, ErrTooManySlides) {
		t.Fatalf("err = %v", err)
	}
}

func TestPackValidatesBeforeWriting(t *testing.T) {
	f := newFixture(t, 0)
	os.WriteFile(filepath.Join(f.dir, "old.txt"), []byte("old"), 0o644)
	// invalid post, bad alignment, missing source: folder untouched each time
	bad := []struct {
		post Post
		m    Media
	}{
		{Post{Title: ""}, Media{Video: f.video, VideoSeconds: 1}},
		{Post{Title: "J"}, Media{Video: f.video, VideoSeconds: 1, Alignment: []byte("x")}},
		{Post{Title: "J"}, Media{Video: filepath.Join(f.src, "nope.mp4"), VideoSeconds: 1}},
	}
	for i, b := range bad {
		if _, err := Pack(f.root, "youtube-shorts", b.post, b.m, f.now); err == nil {
			t.Fatalf("case %d: expected error", i)
		}
		if got := strings.Join(f.names(t), ","); got != "old.txt,post.json" {
			t.Fatalf("case %d: folder changed: %s", i, got)
		}
	}
}

func TestPlatformsHelpers(t *testing.T) {
	for _, p := range Platforms {
		if !KnownPlatform(p) || MaxSeconds(p) <= 0 {
			t.Fatal(p)
		}
	}
	if KnownPlatform("x") || MaxSeconds("x") != 0 {
		t.Fatal("unknown")
	}
	if MaxSeconds("youtube-shorts") != 180 || MaxSeconds("instagram") != 180 || MaxSeconds("facebook") != 90 || MaxSeconds("tiktok") != 600 {
		t.Fatal("limits")
	}
}
