package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeExe(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// fakeYtDlp writes a yt-dlp stand-in that appends its arguments, one per
// line and then "--END--", to the returned log, and then acts like yt-dlp
// for the command given: prints metaFile for -J, writes the subtitle,
// audio or video file named by -o, and prints progress lines for a video.
func fakeYtDlp(t *testing.T, metaFile string) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "yt-dlp")
	log = filepath.Join(dir, "args.log")
	writeExe(t, bin, `log="`+log+`"
for a; do printf '%s\n' "$a" >> "$log"; done
echo "--END--" >> "$log"
out=""; prev=""; mode=""; key=""
for a; do
  case "$prev" in -o) out="$a";; --sub-langs) key="$a";; esac
  case "$a" in -J) mode=meta;; --write-subs|--write-auto-subs) mode=subs;; -x) mode=audio;; --max-filesize) mode=video;; esac
  prev="$a"
done
case "$mode" in
meta) cat "`+metaFile+`" ;;
subs) f=$(printf '%s' "$out" | sed "s/%(ext)s/$key.vtt/"); printf 'WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nhalo\n' > "$f" ;;
audio) f=$(printf '%s' "$out" | sed 's/%(ext)s/mp3/'); printf mp3 > "$f" ;;
video)
  echo "[youtube] abc: Downloading webpage"
  echo "[download] Destination: video.f1.mp4"
  echo "[download]   0.0% of   1.00MiB at  1.00MiB/s ETA 00:01"
  echo "[download]  42.7% of   1.00MiB at  1.00MiB/s ETA 00:01"
  echo "[download]  42.9% of   1.00MiB at  1.00MiB/s ETA 00:01"
  echo "[download] 100% of   1.00MiB in 00:00:01 at 1.00MiB/s"
  echo "[download] Destination: video.f2.m4a"
  echo "[download]  10.0% of   0.10MiB at  1.00MiB/s ETA 00:01"
  echo "[download]  90.0% of   0.10MiB at  1.00MiB/s ETA 00:01"
  echo "[Merger] Merging formats into \"video.mp4\""
  f=$(printf '%s' "$out" | sed 's/%(ext)s/mp4/'); printf mp4 > "$f" ;;
esac
`)
	return bin, log
}

// invocations reads the fake's log back as one argument list per run.
func invocations(t *testing.T, log string) [][]string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	var cur []string
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if l == "--END--" {
			out = append(out, cur)
			cur = nil
			continue
		}
		cur = append(cur, l)
	}
	return out
}

func writeMeta(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "meta.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const sampleMeta = `{
  "id": "abc_DEF-12",
  "title": "Kopi pagi #Shorts",
  "description": "Resep kopi #kopi #Pagi enak.\nLihat https://x.test/#anchor dan #kopi lagi, episode #12, it&#39;s #kopi_susu",
  "uploader": "Kedai Kopi",
  "channel": "Kedai Kopi Channel",
  "uploader_url": "https://www.youtube.com/@kedai",
  "channel_url": "https://www.youtube.com/channel/UC1",
  "upload_date": "20261101",
  "duration": 42.5,
  "view_count": 1234,
  "like_count": 56,
  "comment_count": 7,
  "tags": ["kopi", "resep"],
  "webpage_url": "https://www.youtube.com/watch?v=abc_DEF-12",
  "extractor_key": "Youtube",
  "language": "id",
  "subtitles": {"en": [{"ext": "vtt"}], "live_chat": [{"ext": "json"}], "fr": []},
  "automatic_captions": {"id-orig": [{"ext": "vtt"}], "id": [{"ext": "vtt"}]},
  "formats": [{"format_id": "18"}]
}`

func TestMetaFields(t *testing.T) {
	bin, _ := fakeYtDlp(t, writeMeta(t, sampleMeta))
	r := &Runner{Bin: bin}
	before := time.Now().UTC().Add(-time.Second)
	m, raw, err := r.Meta(context.Background(), "https://youtu.be/abc_DEF-12")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"formats"`) {
		t.Fatalf("raw = %s", raw)
	}
	fetched, err := time.Parse(time.RFC3339, m.FetchedAt)
	if err != nil || fetched.Before(before.Truncate(time.Second)) || !strings.HasSuffix(m.FetchedAt, "Z") {
		t.Fatalf("fetchedAt = %q, %v", m.FetchedAt, err)
	}
	m.FetchedAt = ""
	want := Meta{
		URL:          "https://youtu.be/abc_DEF-12",
		WebpageURL:   "https://www.youtube.com/watch?v=abc_DEF-12",
		Platform:     "youtube",
		ID:           "abc_DEF-12",
		Title:        "Kopi pagi #Shorts",
		Description:  "Resep kopi #kopi #Pagi enak.\nLihat https://x.test/#anchor dan #kopi lagi, episode #12, it&#39;s #kopi_susu",
		Creator:      "Kedai Kopi",
		CreatorURL:   "https://www.youtube.com/@kedai",
		UploadDate:   "20261101",
		Duration:     42.5,
		ViewCount:    1234,
		LikeCount:    56,
		CommentCount: 7,
		Language:     "id",
		Tags:         []string{"kopi", "resep"},
		Hashtags:     []string{"#kopi", "#Pagi", "#kopi_susu", "#Shorts"},
		Subtitles:    map[string]bool{"en": true, "live_chat": true},
		AutoCaptions: map[string]bool{"id-orig": true, "id": true},
	}
	if !reflect.DeepEqual(m, want) {
		t.Fatalf("meta = %#v\nwant %#v", m, want)
	}

	// No uploader: creator from channel. Missing fields are empty, not null.
	bin, _ = fakeYtDlp(t, writeMeta(t, `{"id":"7","extractor_key":"TikTok","channel":"kanal","channel_url":"https://www.tiktok.com/@kanal","webpage_url":"https://www.tiktok.com/@kanal/video/7","view_count":null}`))
	m, _, err = (&Runner{Bin: bin}).Meta(context.Background(), "https://vm.tiktok.com/x/")
	if err != nil {
		t.Fatal(err)
	}
	if m.Creator != "kanal" || m.CreatorURL != "https://www.tiktok.com/@kanal" || m.Platform != "tiktok" ||
		m.Tags == nil || m.Hashtags == nil || len(m.Tags) != 0 || len(m.Hashtags) != 0 || m.ViewCount != 0 {
		t.Fatalf("meta = %#v", m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"url":`, `"webpageUrl":`, `"platform":"tiktok"`, `"id":"7"`, `"title":""`, `"description":""`,
		`"creator":"kanal"`, `"creatorUrl":`, `"uploadDate":""`, `"duration":0`, `"viewCount":0`, `"likeCount":0`,
		`"commentCount":0`, `"tags":[]`, `"hashtags":[]`, `"fetchedAt":`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("meta.json %s lacks %s", b, k)
		}
	}
	if strings.Contains(string(b), "ubtitles") || strings.Contains(string(b), "utoCaptions") {
		t.Errorf("meta.json has caption maps: %s", b)
	}
}

func TestMetaRejectsPlaylist(t *testing.T) {
	for _, typ := range []string{"playlist", "multi_video", "url", "url_transparent"} {
		bin, log := fakeYtDlp(t, writeMeta(t, `{"_type":"`+typ+`","id":"PL1","extractor_key":"YoutubeTab","entries":[]}`))
		_, _, err := (&Runner{Bin: bin}).Meta(context.Background(), "https://www.youtube.com/playlist?list=PL1")
		if !errors.Is(err, ErrNotSingleVideo) || err.Error() != "tautan harus menunjuk ke satu video, bukan playlist atau kanal" {
			t.Errorf("_type %s: err = %v", typ, err)
		}
		if runs := invocations(t, log); len(runs) != 1 || !slices.Contains(runs[0], "--flat-playlist") {
			t.Errorf("_type %s: args %q", typ, runs)
		}
	}
	for _, body := range []string{`{"_type":"video","id":"a","extractor_key":"Youtube"}`, `{"id":"a","extractor_key":"Youtube"}`} {
		bin, _ := fakeYtDlp(t, writeMeta(t, body))
		if _, _, err := (&Runner{Bin: bin}).Meta(context.Background(), "https://youtu.be/a"); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestMetaRejectsLive(t *testing.T) {
	for _, body := range []string{
		`{"id":"a","extractor_key":"Youtube","is_live":true}`,
		`{"id":"a","extractor_key":"Youtube","live_status":"is_live"}`,
		`{"id":"a","extractor_key":"Youtube","live_status":"is_upcoming","is_live":false}`,
	} {
		bin, _ := fakeYtDlp(t, writeMeta(t, body))
		_, _, err := (&Runner{Bin: bin}).Meta(context.Background(), "https://youtu.be/a")
		if !errors.Is(err, ErrLive) || err.Error() != "siaran langsung tidak bisa diambil; tunggu sampai selesai" {
			t.Errorf("%s: err = %v", body, err)
		}
	}
	for _, status := range []string{"was_live", "not_live", "post_live", ""} {
		bin, _ := fakeYtDlp(t, writeMeta(t, `{"id":"a","extractor_key":"Youtube","is_live":false,"live_status":"`+status+`"}`))
		if _, _, err := (&Runner{Bin: bin}).Meta(context.Background(), "https://youtu.be/a"); err != nil {
			t.Errorf("live_status %q: %v", status, err)
		}
	}
}

func TestCaptionsRejectsBadKey(t *testing.T) {
	bin, log := fakeYtDlp(t, writeMeta(t, sampleMeta))
	r := &Runner{Bin: bin}
	for _, key := range []string{"", "all", "-en", "en,all", "../x", "a/b", ".*", "en.*", "x y", strings.Repeat("a", 33)} {
		if _, err := r.Captions(context.Background(), "https://youtu.be/x", key, false, t.TempDir()); err == nil {
			t.Errorf("key %q accepted", key)
		}
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("yt-dlp ran with a bad key")
	}
	// Valid keys work, and only the exact expected file counts.
	for _, key := range []string{"en", "id-orig", "zh-Hans", "pt_BR", strings.Repeat("a", 32)} {
		dir := t.TempDir()
		p, err := r.Captions(context.Background(), "https://youtu.be/x", key, true, dir)
		if err != nil || p != filepath.Join(dir, "captions."+key+".vtt") {
			t.Errorf("key %q: %q, %v", key, p, err)
		}
	}
}

func TestCaptionsIgnoresOtherFiles(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	writeExe(t, bin, `prev=""; for a; do case "$prev" in -o) out="$a";; esac; prev="$a"; done
d=$(dirname "$out"); printf x > "$d/captions.fr.vtt"
`)
	if _, err := (&Runner{Bin: bin}).Captions(context.Background(), "https://youtu.be/x", "en", false, t.TempDir()); err == nil {
		t.Fatal("returned a caption file for another key")
	}
}

func TestMetaBadJSON(t *testing.T) {
	bin, _ := fakeYtDlp(t, writeMeta(t, `not json`))
	if _, _, err := (&Runner{Bin: bin}).Meta(context.Background(), "https://youtu.be/x"); err == nil {
		t.Fatal("no error for bad JSON")
	}
}

func TestFolderName(t *testing.T) {
	cases := []struct {
		m    Meta
		want string
	}{
		{Meta{Platform: "youtube", ID: "abc_DEF-12"}, "youtube-abc_DEF-12"},
		{Meta{Platform: "tiktok", ID: "../../etc/pass wd"}, "tiktok-etcpasswd"},
		{Meta{Platform: "instagram", ID: "Cé☃x\x00y/z"}, "instagram-Cxyz"},
		{Meta{Platform: "youtube", ID: strings.Repeat("a", 70) + "b"}, "youtube-" + strings.Repeat("a", 64)},
		{Meta{Platform: "you/tube", ID: "1"}, "youtube-1"},
	}
	for _, c := range cases {
		if got := FolderName(c.m); got != c.want {
			t.Errorf("FolderName(%q, %q) = %q, want %q", c.m.Platform, c.m.ID, got, c.want)
		}
	}
	// An id with nothing left still gives a stable, non-empty name.
	a := FolderName(Meta{Platform: "youtube", ID: "///", WebpageURL: "https://youtu.be/a"})
	b := FolderName(Meta{Platform: "youtube", ID: "///", WebpageURL: "https://youtu.be/a"})
	if a != b || !strings.HasPrefix(a, "youtube-") || len(a) <= len("youtube-") || strings.ContainsAny(a, "/.") {
		t.Fatalf("FolderName for empty id = %q, %q", a, b)
	}
}

func TestPlatformFromExtractor(t *testing.T) {
	for in, want := range map[string]string{
		"Youtube": "youtube", "YoutubeTab": "youtube", "TikTok": "tiktok", "VMTiktok": "tiktok",
		"Instagram": "instagram", "InstagramIOS": "instagram", "Generic": "generic", "": "",
	} {
		if got := platformFrom(in); got != want {
			t.Errorf("platformFrom(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestArgsEndWithURLAfterDashes(t *testing.T) {
	bin, log := fakeYtDlp(t, writeMeta(t, sampleMeta))
	ffdir := t.TempDir()
	const url = "https://www.youtube.com/watch?v=-abc"
	ctx := context.Background()
	for _, r := range []*Runner{{Bin: bin, FFmpegDir: ffdir}, {Bin: bin}} {
		dir := t.TempDir()
		if _, _, err := r.Meta(ctx, url); err != nil {
			t.Fatal(err)
		}
		vtt, err := r.Captions(ctx, url, "id-orig", true, dir)
		if err != nil || filepath.Dir(vtt) != dir || filepath.Ext(vtt) != ".vtt" {
			t.Fatalf("Captions = %q, %v", vtt, err)
		}
		if _, err := r.Captions(ctx, url, "en", false, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if r.FFmpegDir != "" {
			mp3, err := r.Audio(ctx, url, dir)
			if err != nil || mp3 != filepath.Join(dir, "audio.mp3") {
				t.Fatalf("Audio = %q, %v", mp3, err)
			}
		}
		v, err := r.Video(ctx, url, dir, nil)
		if err != nil || v != filepath.Join(dir, "video.mp4") {
			t.Fatalf("Video = %q, %v", v, err)
		}
	}
	runs := invocations(t, log)
	if len(runs) != 9 {
		t.Fatalf("%d runs, want 9", len(runs))
	}
	for i, args := range runs {
		for _, f := range []string{"--ignore-config", "--no-playlist", "--no-cookies-from-browser", "--no-warnings", "--newline"} {
			if !slices.Contains(args, f) {
				t.Errorf("run %d lacks %s: %q", i, f, args)
			}
		}
		n := len(args)
		if n < 2 || args[n-1] != url || args[n-2] != "--" || slices.Index(args, "--") != n-2 {
			t.Errorf("run %d does not end with -- URL: %q", i, args)
		}
		hasFF := slices.Contains(args, "--ffmpeg-location")
		if want := i < 5; hasFF != want {
			t.Errorf("run %d --ffmpeg-location = %v, want %v: %q", i, hasFF, want, args)
		}
		if hasFF && args[slices.Index(args, "--ffmpeg-location")+1] != ffdir {
			t.Errorf("run %d ffmpeg dir: %q", i, args)
		}
	}
	has := func(args []string, seq ...string) bool {
		for i := range args {
			if i+len(seq) <= len(args) && slices.Equal(args[i:i+len(seq)], seq) {
				return true
			}
		}
		return false
	}
	// With ffmpeg: meta, auto captions, captions, audio, video.
	if !slices.Contains(runs[0], "-J") {
		t.Errorf("meta args: %q", runs[0])
	}
	if !has(runs[1], "--write-auto-subs") || slices.Contains(runs[1], "--write-subs") ||
		!has(runs[1], "--sub-langs", "id-orig") || !has(runs[1], "--sub-format", "vtt") || !slices.Contains(runs[1], "--skip-download") {
		t.Errorf("auto captions args: %q", runs[1])
	}
	if !has(runs[2], "--write-subs") || slices.Contains(runs[2], "--write-auto-subs") || !has(runs[2], "--sub-langs", "en") {
		t.Errorf("captions args: %q", runs[2])
	}
	if !has(runs[3], "-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "5") {
		t.Errorf("audio args: %q", runs[3])
	}
	if !has(runs[4], "-f", "bv*[ext=mp4][height<=1920]+ba[ext=m4a]/b[ext=mp4]/bv*+ba/b", "--merge-output-format", "mp4") ||
		!has(runs[4], "--max-filesize", "500M") {
		t.Errorf("video args with ffmpeg: %q", runs[4])
	}
	// Without ffmpeg: meta, captions, captions, video.
	if !has(runs[8], "-f", "b[ext=mp4]/b") || slices.Contains(runs[8], "--merge-output-format") || !has(runs[8], "--max-filesize", "500M") {
		t.Errorf("video args without ffmpeg: %q", runs[8])
	}
	// Output goes to fixed names in the given folder, never the title.
	for _, i := range []int{1, 3, 4} {
		o := runs[i][slices.Index(runs[i], "-o")+1]
		if strings.Contains(o, "title") || !strings.Contains(o, "%(ext)s") {
			t.Errorf("run %d output template %q", i, o)
		}
	}
}

func TestAudioNeedsFFmpeg(t *testing.T) {
	bin, log := fakeYtDlp(t, writeMeta(t, sampleMeta))
	_, err := (&Runner{Bin: bin}).Audio(context.Background(), "https://youtu.be/x", t.TempDir())
	if !errors.Is(err, ErrNoFFmpeg) || err.Error() != "ffmpeg dibutuhkan untuk transkripsi audio; pasang ffmpeg atau siapkan Remotion" {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Fatal("yt-dlp ran without ffmpeg")
	}
}

func TestRunErrorCarriesLastStderrLine(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	writeExe(t, bin, `echo "[youtube] abc: Downloading webpage"
echo "WARNING: something" >&2
echo "ERROR: [youtube] abc: Video unavailable" >&2
echo "" >&2
exit 1
`)
	_, _, err := (&Runner{Bin: bin}).Meta(context.Background(), "https://youtu.be/abc")
	var re *Error
	if !errors.As(err, &re) || re.Stderr != "ERROR: [youtube] abc: Video unavailable" {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(err.Error(), "Video unavailable") {
		t.Fatalf("message = %q", err)
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatal("exit error not wrapped")
	}
}

func TestCaptionsMissingFile(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	writeExe(t, bin, "exit 0\n")
	if _, err := (&Runner{Bin: bin}).Captions(context.Background(), "https://youtu.be/x", "en", false, t.TempDir()); err == nil {
		t.Fatal("no error when no subtitle was written")
	}
	if _, err := (&Runner{Bin: bin}).Video(context.Background(), "https://youtu.be/x", t.TempDir(), nil); err == nil {
		t.Fatal("no error when no video was written")
	}
}

func TestVideoFallsBackToWebm(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	writeExe(t, bin, `prev=""; for a; do case "$prev" in -o) out="$a";; esac; prev="$a"; done
d=$(dirname "$out"); printf x > "$d/video.webm.part"; printf x > "$d/video.webm"
`)
	dir := t.TempDir()
	v, err := (&Runner{Bin: bin}).Video(context.Background(), "https://youtu.be/x", dir, nil)
	if err != nil || v != filepath.Join(dir, "video.webm") {
		t.Fatalf("Video = %q, %v", v, err)
	}
}

func TestVideoProgress(t *testing.T) {
	bin, _ := fakeYtDlp(t, writeMeta(t, sampleMeta))
	var got []int
	_, err := (&Runner{Bin: bin, FFmpegDir: t.TempDir()}).Video(context.Background(), "https://youtu.be/x", t.TempDir(), func(p int) {
		got = append(got, p)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 3 || got[len(got)-1] != 100 {
		t.Fatalf("progress = %v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i] <= got[i-1] {
			t.Fatalf("progress not rising: %v", got)
		}
	}
}

// TestRunKillsTreeOnTimeout: a yt-dlp that hangs with a child in a process
// group of its own; when the context ends, both die.
func TestRunKillsTreeOnTimeout(t *testing.T) {
	perl, err := exec.LookPath("perl")
	if err != nil {
		t.Skip("perl tidak ada")
	}
	pidFile := filepath.Join(t.TempDir(), "pids")
	bin := filepath.Join(t.TempDir(), "yt-dlp")
	writeExe(t, bin, `"`+perl+`" -e 'setpgrp(0,0); sleep 60' &
echo "$$ $!" > "`+pidFile+`.tmp"
mv "`+pidFile+`.tmp" "`+pidFile+`"
wait
`)
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err = (&Runner{Bin: bin}).Meta(ctx, "https://youtu.be/x")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("Meta did not return promptly")
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	var parent, child int
	if _, err := fmt.Sscan(string(b), &parent, &child); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for pidAlive(parent) || pidAlive(child) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(child, syscall.SIGKILL)
			_ = syscall.Kill(parent, syscall.SIGKILL)
			t.Fatalf("survived: yt-dlp %v, child %v", pidAlive(parent), pidAlive(child))
		}
		time.Sleep(50 * time.Millisecond)
	}
}
