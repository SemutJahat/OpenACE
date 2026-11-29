package skills

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var wantNames = []string{
	"carousel-design", "character-sheet", "content-blueprint", "content-planning", "copywriting-format", "export-package", "motion-animation", "narration-tts",
	"platform-specs", "reference-breakdown", "remotion-composition", "research-sources", "review-rubric", "script-short-explainer",
	"script-short-story", "shot-pattern", "shot-pattern-animation", "storyboard-format", "storyboard-timing", "title-narration", "visual-style", "visual-style-analysis",
}

func openTmp(t *testing.T) (*Library, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "skills")
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return lib, root
}

func TestSeedCopiesBuiltins(t *testing.T) {
	lib, root := openTmp(t)
	list, err := lib.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(wantNames) {
		t.Fatalf("got %d skills", len(list))
	}
	for i, s := range list {
		if s.Name != wantNames[i] || !s.Builtin || s.Edited {
			t.Fatalf("skill %d: %+v", i, s)
		}
		if _, err := os.Stat(filepath.Join(root, s.Name, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
}

// A built-in folder without SKILL.md (a seed that crashed half-way) is
// seeded again on the next Open; the owner's other files stay.
func TestSeedRepairsFolderWithoutSkillMD(t *testing.T) {
	_, root := openTmp(t)
	dir := filepath.Join(root, "visual-style")
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "catatan.txt"), []byte("milik saya"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("visual-style")
	if err != nil || !s.Builtin || s.Edited || !strings.Contains(content, "name: visual-style") {
		t.Fatalf("skill %+v err %v", s, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "catatan.txt")); err != nil || string(b) != "milik saya" {
		t.Fatalf("owner file %q %v", b, err)
	}
}

func TestSeedKeepsEdits(t *testing.T) {
	lib, root := openTmp(t)
	edited := "---\nname: research-sources\ndescription: punya saya\n---\nisi baru\n"
	if err := lib.Put("research-sources", edited); err != nil {
		t.Fatal(err)
	}
	lib2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	_, content, err := lib2.Get("research-sources")
	if err != nil || content != edited {
		t.Fatalf("content=%q err=%v", content, err)
	}
	s, _, _ := lib2.Get("research-sources")
	if !s.Edited || !s.Builtin {
		t.Fatalf("%+v", s)
	}
}

// An untouched copy of an old built-in SKILL.md is replaced with the
// current one at start, and then counts as not edited.
func TestSeedUpgradesOldBuiltin(t *testing.T) {
	for _, file := range []string{"content-blueprint-be1ae26.md", "content-blueprint-3d03f1c.md"} {
		t.Run(file, func(t *testing.T) {
			old, err := os.ReadFile(filepath.Join("testdata", file))
			if err != nil {
				t.Fatal(err)
			}
			_, root := openTmp(t)
			md := filepath.Join(root, "content-blueprint", "SKILL.md")
			if err := os.WriteFile(md, old, 0o644); err != nil {
				t.Fatal(err)
			}
			lib, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			s, content, err := lib.Get("content-blueprint")
			emb, _ := builtinSkillMD("content-blueprint")
			if err != nil || content != string(emb) || s.Edited || !s.Builtin {
				t.Fatalf("skill %+v err %v; upgraded = %v", s, err, content == string(emb))
			}
		})
	}
}

// An edited copy of an old built-in is the owner's and stays, even when
// only one byte differs from the old version.
func TestSeedKeepsEditedOldBuiltin(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "content-blueprint-be1ae26.md"))
	if err != nil {
		t.Fatal(err)
	}
	edited := append(append([]byte{}, old...), '\n')
	_, root := openTmp(t)
	md := filepath.Join(root, "content-blueprint", "SKILL.md")
	if err := os.WriteFile(md, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("content-blueprint")
	if err != nil || content != string(edited) || !s.Edited {
		t.Fatalf("skill %+v err %v", s, err)
	}
}

// A missing built-in is seeded as before, and the old-version list only
// names built-ins.
func TestSeedMissingBuiltinAndOldList(t *testing.T) {
	_, root := openTmp(t)
	if err := os.RemoveAll(filepath.Join(root, "content-blueprint")); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("content-blueprint")
	emb, _ := builtinSkillMD("content-blueprint")
	if err != nil || content != string(emb) || s.Edited {
		t.Fatalf("skill %+v err %v", s, err)
	}
	for name, sums := range oldBuiltinSkills {
		emb, ok := builtinSkillMD(name)
		if !ok || len(sums) == 0 {
			t.Fatalf("old versions for %q: builtin %v, %d sums", name, ok, len(sums))
		}
		for _, sum := range sums {
			if sum == sha256Hex(emb) {
				t.Fatalf("%s: the current version is listed as old", name)
			}
		}
	}
	old, _ := os.ReadFile(filepath.Join("testdata", "content-blueprint-be1ae26.md"))
	if !slices.Contains(oldBuiltinSkills["content-blueprint"], sha256Hex(old)) {
		t.Fatal("content-blueprint at be1ae26 is not listed")
	}
}

// A symlinked SKILL.md is never upgraded through, even when its target
// holds an old version.
func TestSeedSkipsSymlinkedOldBuiltin(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "content-blueprint-be1ae26.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, root := openTmp(t)
	target := filepath.Join(t.TempDir(), "elsewhere.md")
	if err := os.WriteFile(target, old, 0o644); err != nil {
		t.Fatal(err)
	}
	md := filepath.Join(root, "content-blueprint", "SKILL.md")
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, md); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(md); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(target); string(b) != string(old) {
		t.Fatal("target rewritten")
	}
}

func TestPutValidates(t *testing.T) {
	lib, _ := openTmp(t)
	good := "---\nname: abc\ndescription: \"ok\"\n---\nx"
	cases := map[string][2]string{
		"bad name":       {"Bad Name", good},
		"no frontmatter": {"abc", "no frontmatter here"},
		"no description": {"abc", "---\nname: abc\n---\nx"},
		"name mismatch":  {"abc", "---\nname: other\ndescription: d\n---\nx"},
		"unclosed":       {"abc", "---\nname: abc\ndescription: d\n"},
	}
	for label, c := range cases {
		if err := lib.Put(c[0], c[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err=%v", label, err)
		}
	}
	if err := lib.Put("abc", good); err != nil {
		t.Fatal(err)
	}
	s, _, err := lib.Get("abc")
	if err != nil || s.Description != "ok" || s.Builtin {
		t.Fatalf("%+v %v", s, err)
	}
}

func writeSkill(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	md := "---\nname: " + name + "\ndescription: skill impor\n---\nbody\n"
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(md), 0o644)
	os.WriteFile(filepath.Join(dir, "scripts", "run.sh"), []byte("echo hi"), 0o644)
}

func TestImportClaudeSkill(t *testing.T) {
	lib, root := openTmp(t)
	src := t.TempDir()
	writeSkill(t, src, "impor-satu")
	s, err := lib.Import(src)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "impor-satu" || s.Builtin {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(root, "impor-satu", "scripts", "run.sh")); err != nil {
		t.Fatal(err)
	}
	p, err := lib.Path("impor-satu")
	if err != nil || p != filepath.Join(root, "impor-satu") {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := lib.Path("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestImportRejectsSymlinkAndDuplicate(t *testing.T) {
	lib, root := openTmp(t)
	src := t.TempDir()
	writeSkill(t, src, "dengan-link")
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(src); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "dengan-link")); !os.IsNotExist(err) {
		t.Fatal("the folder must not remain")
	}
	src2 := t.TempDir()
	writeSkill(t, src2, "research-sources")
	if _, err := lib.Import(src2); !errors.Is(err, ErrExists) {
		t.Fatalf("dup: %v", err)
	}
	src3 := t.TempDir() // tanpa SKILL.md
	if _, err := lib.Import(src3); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty: %v", err)
	}
}

func TestImportLimits(t *testing.T) {
	lib, _ := openTmp(t)
	src := t.TempDir()
	writeSkill(t, src, "banyak")
	for i := 0; i < 201; i++ {
		os.WriteFile(filepath.Join(src, "f"+strings.Repeat("x", 1)+string(rune('a'+i%26))+string(rune('a'+i/26))), []byte("x"), 0o644)
	}
	if _, err := lib.Import(src); !errors.Is(err, ErrInvalid) {
		t.Fatalf("files: %v", err)
	}
}

func TestDeleteBuiltinRefused(t *testing.T) {
	lib, root := openTmp(t)
	if err := lib.Delete("review-rubric"); !errors.Is(err, ErrBuiltin) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "review-rubric")); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeSkill(t, src, "punyaku")
	lib.Import(src)
	if err := lib.Delete("punyaku"); err != nil {
		t.Fatal(err)
	}
	if err := lib.Delete("punyaku"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestResetRestoresBuiltin(t *testing.T) {
	lib, _ := openTmp(t)
	_, orig, _ := lib.Get("platform-specs")
	lib.Put("platform-specs", "---\nname: platform-specs\ndescription: x\n---\nubah")
	s, _, _ := lib.Get("platform-specs")
	if !s.Edited {
		t.Fatal("must be Edited")
	}
	if err := lib.Reset("platform-specs"); err != nil {
		t.Fatal(err)
	}
	s, content, _ := lib.Get("platform-specs")
	if s.Edited || content != orig {
		t.Fatal("was not restored")
	}
	if err := lib.Reset("tidak-ada"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestBuiltinsAllParse(t *testing.T) {
	lib, _ := openTmp(t)
	list, _ := lib.List()
	if len(list) != len(wantNames) {
		t.Fatalf("got %d", len(list))
	}
	for _, s := range list {
		if s.Name == "" || s.Description == "" {
			t.Errorf("%+v", s)
		}
		_, c, _ := lib.Get(s.Name)
		n := len(strings.Split(strings.TrimSpace(c), "\n"))
		lo, hi := 15, 60
		if s.Name == "remotion-composition" || s.Name == "export-package" {
			lo, hi = 40, 90
		}
		if n < lo || n > hi {
			t.Errorf("%s: %d lines", s.Name, n)
		}
	}
	for _, name := range []string{"character-sheet", "visual-style"} {
		_, c, _ := lib.Get(name)
		if !strings.Contains(c, `openace asset search`) || !strings.Contains(c, `openace asset save`) {
			t.Errorf("%s lacks asset search/save", name)
		}
	}
}

func TestRemotionCompositionSkill(t *testing.T) {
	lib, _ := openTmp(t)
	s, c, err := lib.Get("remotion-composition")
	if err != nil || !s.Builtin || s.Description == "" {
		t.Fatalf("%+v %v", s, err)
	}
	fm, err := parseFrontmatter(c)
	if err != nil || fm["name"] != "remotion-composition" || fm["description"] == "" {
		t.Fatalf("frontmatter %v %v", fm, err)
	}
	for _, w := range []string{
		"remotion/src/data/video.json", "remotion/src/data/carousel.json", "Main.tsx", "Slide.tsx",
		`"transitionSeconds"`, `"combineMs"`, `"motion"`, `"accent"`, "design/style.md", "alignment.json",
		`staticFile("design/`, "250 px", "420 px", "80 px",
		`openace render frames --composition Main --count 6`, `openace render video`,
		`openace render frames --in renders/video.mp4`, `--composition Slide --props '{"index":`,
		"SlideSquare", "1020000", "follow the carousel steps only", "slide N does not exist; slide count is M",
		"timing.ts", "types.ts", "registerRoot(RemotionRoot)", "tail",
		"design/carousel.md", "Ratio:", `"layout":"card"`, "## Video or carousel", `openace artifact list`, "report",
	} {
		if !strings.Contains(c, w) {
			t.Errorf("skill missing %q", w)
		}
	}
}

func TestContentBlueprintSkill(t *testing.T) {
	lib, _ := openTmp(t)
	s, c, err := lib.Get("content-blueprint")
	if err != nil || !s.Builtin || s.Description == "" {
		t.Fatalf("%+v %v", s, err)
	}
	fm, err := parseFrontmatter(c)
	if err != nil || fm["name"] != "content-blueprint" || fm["description"] == "" {
		t.Fatalf("frontmatter %v %v", fm, err)
	}
	for _, w := range []string{
		`openace fetch`, `openace transcribe`, "source/lokal-", "meta.json", "transcript.json",
		"[m:ss]", "## Origin", "Taken from outside: <url>", "yt-dlp", "Video tools page", "--meta --transcript",
		"source/transcript.md", "source/blueprint.md",
	} {
		if !strings.Contains(c, w) {
			t.Errorf("skill missing %q", w)
		}
	}
	if n := strings.Count(c, "\n") + 1; n < 40 || n > 90 {
		t.Errorf("skill is %d lines, must be 40-90", n)
	}
	if strings.Contains(c, "Jangan menyalin naskah") {
		t.Error("old prohibition is still there")
	}
}

func TestValidName(t *testing.T) {
	for n, want := range map[string]bool{"a": true, "a-b1": true, "-a": false, "A": false, "a/b": false, "": false, "..": false, strings.Repeat("a", 64): false, strings.Repeat("a", 63): true} {
		if ValidName(n) != want {
			t.Errorf("%q", n)
		}
	}
}

// The review-rubric before Plan 6 (approve/revise/reject, six criteria) is
// replaced when untouched.
func TestOldReviewRubricRefreshed(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "review-rubric-old.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(oldBuiltinSkills["review-rubric"], sha256Hex(old)) {
		t.Fatal("old review-rubric is not registered")
	}
	_, root := openTmp(t)
	md := filepath.Join(root, "review-rubric", "SKILL.md")
	if err := os.WriteFile(md, old, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("review-rubric")
	emb, _ := builtinSkillMD("review-rubric")
	if err != nil || content != string(emb) || s.Edited || !s.Builtin || content == string(old) {
		t.Fatalf("skill %+v err %v", s, err)
	}
}

// The platform-specs before Plan 7 (no Facebook Reels row) is replaced when untouched.
func TestOldPlatformSpecsRefreshed(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "platform-specs-old.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(oldBuiltinSkills["platform-specs"], sha256Hex(old)) {
		t.Fatal("old platform-specs is not registered")
	}
	_, root := openTmp(t)
	md := filepath.Join(root, "platform-specs", "SKILL.md")
	if err := os.WriteFile(md, old, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("platform-specs")
	emb, _ := builtinSkillMD("platform-specs")
	if err != nil || content != string(emb) || s.Edited || !s.Builtin || content == string(old) || !strings.Contains(content, "Facebook Reels") {
		t.Fatalf("skill %+v err %v", s, err)
	}
}

// The narration-tts shipped before judul-ke-video (storyboard-only narration,
// no brief/voice.txt) is replaced when untouched.
func TestOldNarrationTTSRefreshed(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "narration-tts-old.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(oldBuiltinSkills["narration-tts"], sha256Hex(old)) {
		t.Fatal("old narration-tts is not registered")
	}
	_, root := openTmp(t)
	md := filepath.Join(root, "narration-tts", "SKILL.md")
	if err := os.WriteFile(md, old, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("narration-tts")
	emb, _ := builtinSkillMD("narration-tts")
	if err != nil || content != string(emb) || s.Edited || !s.Builtin || content == string(old) || !strings.Contains(content, "brief/item.md") {
		t.Fatalf("skill %+v err %v", s, err)
	}
}

// The narration-tts from before ElevenLabs was removed (MP3 for ElevenLabs
// voices) is replaced when untouched; the new one is Gemini only.
func TestElevenLabsNarrationTTSRefreshed(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "narration-tts-elevenlabs.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(oldBuiltinSkills["narration-tts"], sha256Hex(old)) {
		t.Fatal("the ElevenLabs narration-tts is not registered")
	}
	_, root := openTmp(t)
	md := filepath.Join(root, "narration-tts", "SKILL.md")
	if err := os.WriteFile(md, old, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("narration-tts")
	emb, _ := builtinSkillMD("narration-tts")
	if err != nil || content != string(emb) || s.Edited || !s.Builtin || content == string(old) {
		t.Fatalf("skill %+v err %v", s, err)
	}
	for _, bad := range []string{"ElevenLabs", "narration.mp3"} {
		if strings.Contains(content, bad) {
			t.Errorf("narration-tts still mentions %q", bad)
		}
	}
}

func TestContentPlanningSkill(t *testing.T) {
	lib, _ := openTmp(t)
	s, c, err := lib.Get("content-planning")
	if err != nil || !s.Builtin {
		t.Fatalf("%+v %v", s, err)
	}
	if _, _, err := validate(c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c, "plan save --file plan/plan.json") || !strings.Contains(s.Description, "Use when") {
		t.Errorf("skill content missing: %q", s.Description)
	}
	if strings.Contains(c, `openace fetch`) {
		t.Error("the skill must not tell the role to use fetch (blocked for this role)")
	}
}

func TestNewSkillsContent(t *testing.T) {
	lib, _ := openTmp(t)
	want := map[string][]string{
		"title-narration": {"brief/item.md", "script/narration.txt", "script/sources.json", "15–30", "30–60", "60–90", "2.3 words per second", "at most 5",
			"script/narration.json", "<short pause>", "<long pause>", "<breath>", "<laugh>", "<chuckle>", "<sigh>", "<gasp>", "gemini:"},
		"storyboard-timing": {"audio/alignment.json", "start", "end", "0.5 seconds", "script/storyboard.json"},
		"motion-animation": {"brief/visual.md", "Frame rate (fixed)", "brief/persona.md", "motion.json", "src/scenes/index.ts",
			"--composition Motion", "render frames", "sans-serif", "Root.tsx", "audio/narration.wav"},
		"narration-tts": {"script/narration.txt", "brief/voice.txt", "brief/item.md", "also when that file already exists",
			"audio/narration.wav", "script/narration.json", "up to 4 minutes", "narration.json does not match narration.txt", "brief/persona.md", "without `--voice`", "gemini:"},
		"remotion-composition": {"audio/narration.wav"},
	}
	for name, subs := range want {
		_, c, err := lib.Get(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, w := range subs {
			if !strings.Contains(c, w) {
				t.Errorf("%s missing %q", name, w)
			}
		}
	}
	_, tn, _ := lib.Get("title-narration")
	if !strings.Contains(tn, `"url"`) || strings.Contains(tn, `{"sources"`) {
		t.Error("title-narration: sources.json must be an array of title, site, url")
	}
	_, c, _ := lib.Get("motion-animation")
	if !strings.Contains(c, "Root.tsx") || !strings.Contains(c, "Do not edit `Root.tsx`") {
		t.Error("motion-animation: must say not to edit Root.tsx")
	}
}

// Audio length is never judged: neither narration-tts nor review-rubric may
// turn a duration into a `partly` or a `revisi`.
func TestAudioLengthNeverJudged(t *testing.T) {
	lib, _ := openTmp(t)
	check := func(name string, absent, present []string) {
		_, c, err := lib.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range absent {
			if strings.Contains(c, s) {
				t.Errorf("%s still contains %q", name, s)
			}
		}
		for _, s := range present {
			if !strings.Contains(c, s) {
				t.Errorf("%s does not contain %q", name, s)
			}
		}
	}
	check("narration-tts", []string{"10 persen", "10 percent"}, []string{"The duration is not limited"})
	check("review-rubric", []string{"Durasi sesuai batas platform", "durasi sesuai platform", "within the platform limit"}, []string{"Duration is not a reason", "`revisi`"})
}

func TestBuiltinSkillsAreShellNeutral(t *testing.T) {
	lib, _ := openTmp(t)
	for _, name := range wantNames {
		_, c, err := lib.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(c, "$OPENACE_BIN") {
			t.Errorf("%s contains $OPENACE_BIN", name)
		}
	}
}

// An untouched Indonesian built-in skill from before the English translation
// is replaced with the English version; an edited one is kept.
func TestIndonesianSkillRefreshed(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "title-narration-id.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(oldBuiltinSkills["title-narration"], sha256Hex(old)) {
		t.Fatal("Indonesian title-narration is not registered")
	}
	_, root := openTmp(t)
	md := filepath.Join(root, "title-narration", "SKILL.md")
	if err := os.WriteFile(md, old, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("title-narration")
	emb, _ := builtinSkillMD("title-narration")
	if err != nil || content != string(emb) || s.Edited || content == string(old) {
		t.Fatalf("skill %+v err %v", s, err)
	}

	edited := append(append([]byte{}, old...), "\nCatatan pemilik.\n"...)
	_, root = openTmp(t)
	md = filepath.Join(root, "title-narration", "SKILL.md")
	if err := os.WriteFile(md, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, content, err := lib.Get("title-narration"); err != nil || content != string(edited) {
		t.Fatalf("edited skill replaced: err %v", err)
	}
}

// The visual-style-analysis from before the reference breakdown is upgraded
// to the version that runs `openace shots` and writes a Shot pattern.
func TestUpgradeVisualStyleAnalysis(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "visual-style-analysis-before-breakdown.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, root := openTmp(t)
	if err := os.WriteFile(filepath.Join(root, "visual-style-analysis", "SKILL.md"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	s, content, err := lib.Get("visual-style-analysis")
	emb, _ := builtinSkillMD("visual-style-analysis")
	if err != nil || content != string(emb) || s.Edited {
		t.Fatalf("skill %+v err %v", s, err)
	}
	for _, want := range []string{"openace shots", "reference-breakdown", "## Shot pattern", "At least one new video"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q", want)
		}
	}
}

// The two new skills credit rea-video and stay within their roles' scope.
func TestReferenceBreakdownSkills(t *testing.T) {
	rb, _ := builtinSkillMD("reference-breakdown")
	for _, want := range []string{"rea-video", "Apache-2.0", "openace shots", "## Shot pattern",
		"| # | seconds | share of video | narrative role | method | rebuild route | shot size / camera | transition | visual pattern |"} {
		if !strings.Contains(string(rb), want) {
			t.Errorf("reference-breakdown missing %q", want)
		}
	}
	sp, _ := builtinSkillMD("shot-pattern")
	for _, want := range []string{"## Shot pattern", "factor is above 1.5", "factor is below 0.67", "never the hook", "at least one word", "\"route\"", "\"pattern\""} {
		if !strings.Contains(string(sp), want) {
			t.Errorf("shot-pattern missing %q", want)
		}
	}
	// The Storyboarder makes no images, so its skill never runs the image tool.
	if strings.Contains(string(sp), "openace image") {
		t.Error("shot-pattern runs openace image")
	}
	sa, _ := builtinSkillMD("shot-pattern-animation")
	for _, want := range []string{"## Shot pattern", "openace image --prompt", "--size 1080x1920", "same set as", "animate that scene in code"} {
		if !strings.Contains(string(sa), want) {
			t.Errorf("shot-pattern-animation missing %q", want)
		}
	}
}

// The three skills that told the owner to install yt-dlp "on the Agents page"
// now name the Video tools page; untouched older copies are upgraded.
func TestUpgradeAgentsPageSkills(t *testing.T) {
	for _, name := range []string{"copywriting-format", "visual-style-analysis", "content-blueprint"} {
		old, err := os.ReadFile(filepath.Join("testdata", name+"-agents-page.md"))
		if err != nil {
			t.Fatal(err)
		}
		_, root := openTmp(t)
		if err := os.WriteFile(filepath.Join(root, name, "SKILL.md"), old, 0o644); err != nil {
			t.Fatal(err)
		}
		lib, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		s, content, err := lib.Get(name)
		emb, _ := builtinSkillMD(name)
		if err != nil || content != string(emb) || s.Edited || content == string(old) {
			t.Fatalf("%s: skill %+v err %v", name, s, err)
		}
		if !strings.Contains(content, "on the Video tools page") || strings.Contains(content, "Agents page") {
			t.Errorf("%s: wrong page name", name)
		}

		edited := append(append([]byte{}, old...), "\nOwner note.\n"...)
		_, root = openTmp(t)
		if err := os.WriteFile(filepath.Join(root, name, "SKILL.md"), edited, 0o644); err != nil {
			t.Fatal(err)
		}
		lib, err = Open(root)
		if err != nil {
			t.Fatal(err)
		}
		if _, content, err := lib.Get(name); err != nil || content != string(edited) {
			t.Fatalf("%s: edited skill replaced: err %v", name, err)
		}
	}
}
