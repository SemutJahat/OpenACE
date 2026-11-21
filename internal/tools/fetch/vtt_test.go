package fetch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPickCaption(t *testing.T) {
	set := func(keys ...string) map[string]bool {
		m := map[string]bool{}
		for _, k := range keys {
			m[k] = true
		}
		return m
	}
	// With an explicit lang, the plan's order holds; fallback is ignored.
	cases := []struct {
		name     string
		subs     []string
		auto     []string
		lang     string
		wantKey  string
		wantAuto bool
		wantOK   bool
	}{
		{"subtitle exact lang", []string{"en", "id"}, []string{"id-orig", "id"}, "id", "id", false, true},
		{"subtitle lang prefix", []string{"en", "id-ID"}, []string{"id-orig"}, "id", "id-ID", false, true},
		{"subtitle exact beats prefix", []string{"id-ID", "id"}, nil, "id", "id", false, true},
		{"prefix is not a lang", []string{"idx"}, []string{"id-orig", "id"}, "id", "id-orig", true, true},
		{"auto prefers orig", nil, []string{"en", "id", "id-orig"}, "id", "id-orig", true, true},
		{"auto lang without orig", nil, []string{"en", "id"}, "id", "id", true, true},
		{"subtitle en fallback", []string{"en", "fr"}, []string{"en-orig", "en"}, "id", "en", false, true},
		{"subtitle en prefix fallback", []string{"en-US"}, []string{"en-orig"}, "id", "en-US", false, true},
		{"auto en fallback", []string{"fr"}, []string{"fr-orig", "en", "de"}, "id", "en", true, true},
		{"auto en-orig fallback", nil, []string{"en", "en-orig"}, "id", "en-orig", true, true},
		{"case insensitive", []string{"ID"}, nil, "id", "ID", false, true},
		{"live chat ignored", []string{"live_chat"}, nil, "en", "", false, false},
		{"nothing", []string{"fr"}, []string{"de"}, "id", "", false, false},
		{"unsafe keys skipped", []string{"id-../../x", "id-a/b", "id-.*"}, []string{"id-orig"}, "id", "id-orig", true, true},
		{"unsafe en skipped", []string{"en-,all"}, []string{"en"}, "id", "en", true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := Meta{Language: "fr", Subtitles: set(c.subs...), AutoCaptions: set(c.auto...)}
			key, auto, ok := PickCaption(m, c.lang, "de")
			if key != c.wantKey || auto != c.wantAuto || ok != c.wantOK {
				t.Fatalf("PickCaption = %q, %v, %v; want %q, %v, %v", key, auto, ok, c.wantKey, c.wantAuto, c.wantOK)
			}
		})
	}

	// Without one, the video's own language wins: its manual subtitles,
	// then any -orig track, then the fallback (production) language, then en.
	source := []struct {
		name     string
		language string
		subs     []string
		auto     []string
		fallback string
		wantKey  string
		wantAuto bool
		wantOK   bool
	}{
		{"source manual subtitles", "en", []string{"id", "en"}, []string{"en-orig", "id"}, "id", "en", false, true},
		{"source manual with region", "en", []string{"id", "en-US"}, []string{"en-orig"}, "id", "en-US", false, true},
		{"source language with region", "en-US", []string{"id", "en"}, nil, "id", "en", false, true},
		{"orig beats production manual", "en", []string{"id"}, []string{"id", "en", "en-orig"}, "id", "en-orig", true, true},
		{"orig without language field", "", []string{"id"}, []string{"id", "fr-orig", "en"}, "id", "fr-orig", true, true},
		{"orig of source language first", "es", nil, []string{"en-orig", "es-orig"}, "id", "es-orig", true, true},
		{"orig sorted when none matches", "", nil, []string{"pt-orig", "en-orig"}, "id", "en-orig", true, true},
		{"production manual without orig", "", []string{"en", "id"}, []string{"id"}, "id", "id", false, true},
		{"production auto without orig", "", nil, []string{"en", "id"}, "id", "id", true, true},
		{"en manual last", "ja", []string{"en"}, []string{"fr"}, "id", "en", false, true},
		{"en auto last", "", []string{"fr"}, []string{"de", "en"}, "id", "en", true, true},
		{"no fallback goes to en", "", []string{"id"}, []string{"en"}, "", "en", true, true},
		{"unsafe orig skipped", "", nil, []string{"x.*-orig", "id"}, "id", "id", true, true},
		{"nothing", "ja", []string{"fr"}, []string{"de"}, "id", "", false, false},
	}
	for _, c := range source {
		t.Run(c.name, func(t *testing.T) {
			m := Meta{Language: c.language, Subtitles: set(c.subs...), AutoCaptions: set(c.auto...)}
			key, auto, ok := PickCaption(m, "", c.fallback)
			if key != c.wantKey || auto != c.wantAuto || ok != c.wantOK {
				t.Fatalf("PickCaption = %q, %v, %v; want %q, %v, %v", key, auto, ok, c.wantKey, c.wantAuto, c.wantOK)
			}
		})
	}
}

// A YouTube auto-caption file as yt-dlp writes it: every line appears once
// with word timings, then again as the first line of the next cue while
// the next line rolls in, with 10 ms "frozen" cues in between.
const rollingVTT = `WEBVTT
Kind: captions
Language: en

00:00:00.160 --> 00:00:02.869 align:start position:0%
{SP}
hey<00:00:00.480><c> guys</c><00:00:00.880><c> welcome</c>

00:00:02.869 --> 00:00:02.879 align:start position:0%
hey guys welcome
{SP}

00:00:02.879 --> 00:00:05.150 align:start position:0%
hey guys welcome
to<00:00:03.120><c> my</c><00:00:03.360><c> channel</c>

00:00:05.150 --> 00:00:05.160 align:start position:0%
to my channel
{SP}

00:00:05.160 --> 00:00:07.000 align:start position:0%
to my channel
it&#39;s<00:00:05.500><c> &amp;</c><c.colorE5E5E5> great</c>

00:00:07.000 --> 00:00:08.000 align:start position:0%
{SP}
{SP}
`

func TestParseVTTRollingAutoCaptions(t *testing.T) {
	want := []Segment{
		{0.16, 2.869, "hey guys welcome"},
		{2.879, 5.15, "to my channel"},
		{5.16, 7, "it's & great"},
	}
	// "{SP}" is the " " line YouTube writes; editors may strip it.
	for name, in := range map[string]string{
		"as written":      strings.ReplaceAll(rollingVTT, "{SP}", " "),
		"spaces stripped": strings.ReplaceAll(rollingVTT, "{SP}", ""),
	} {
		segs, err := ParseVTT(strings.NewReader(in))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(segs, want) {
			t.Fatalf("%s: segments = %#v\nwant %#v", name, segs, want)
		}
	}
}

func TestParseVTTPlain(t *testing.T) {
	in := "\ufeffWEBVTT\r\n\r\nNOTE a comment\r\nspanning lines\r\n\r\nSTYLE\r\n::cue { color: red }\r\n\r\n" +
		"1\r\n01:02.500 --> 01:04.000\r\n<v Ana>Halo semua</v>\r\n\r\n" +
		"intro-2\r\n1:00:00.000 --> 1:00:01,250 line:90%\r\nbaris satu\r\nbaris dua\r\n\r\n" +
		"00:00:09.000 --> 00:00:10.000\r\n<b></b>\r\n"
	segs, err := ParseVTT(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Segment{
		{62.5, 64, "Halo semua"},
		{3600, 3601.25, "baris satu baris dua"},
	}
	if !reflect.DeepEqual(segs, want) {
		t.Fatalf("segments = %#v\nwant %#v", segs, want)
	}
}

func TestWriteTranscript(t *testing.T) {
	dir := t.TempDir()
	segs := []Segment{{0, 2.1, "halo"}, {65.4, 70, "dunia"}}
	if err := WriteTranscript(dir, "auto-captions", "id", segs); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "transcript.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Source   string `json:"source"`
		Language string `json:"language"`
		Segments []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Source != "auto-captions" || got.Language != "id" || len(got.Segments) != 2 ||
		got.Segments[1].Start != 65.4 || got.Segments[1].End != 70 || got.Segments[1].Text != "dunia" {
		t.Fatalf("transcript.json = %s", b)
	}
	txt, err := os.ReadFile(filepath.Join(dir, "transcript.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(txt) != "[0:00] halo\n[1:05] dunia\n" {
		t.Fatalf("transcript.txt = %q", txt)
	}

	empty := t.TempDir()
	if err := WriteTranscript(empty, "stt", "", nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(empty, "transcript.json"))
	if !strings.Contains(string(b), `"segments": []`) && !strings.Contains(string(b), `"segments":[]`) {
		t.Fatalf("empty transcript.json = %s", b)
	}
}
