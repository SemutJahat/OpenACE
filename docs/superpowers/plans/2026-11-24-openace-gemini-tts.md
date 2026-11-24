# Gemini narration voices (expressive) — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A persona can narrate with a Gemini voice (`gemini-3.8-flash-tts`). The narration is styled per line and can carry expression tags, and Scribe supplies the word timings, so nothing after the voice step changes.

**Architecture:**
- A voice reference string (`gemini:<Name>`, or anything else as an ElevenLabs voice ID) selects the provider everywhere: persona, `tts.voice`, `brief/voice.txt` and `openace tts --voice`.
- `internal/tools/tts` gains a Gemini client, the narration-script parser and tag rules, and a word matcher. The matcher lays Scribe timings onto the script's own words.
- `runTTS` branches on the provider. The ElevenLabs path stays byte-for-byte the same.
- Skills and the Narrator role learn the WAV / `narration.json` path, and the web voice pickers list both providers.

**Tech Stack:** Go 1.27 (tools/tts, server, catalog, skills), React + TypeScript (web).

**Spec:** docs/superpowers/specs/2026-11-24-openace-gemini-tts-design.md. It is Indonesian; read it first. It is the authority.

## Global Constraints

- **Dependencies and languages:**
  - no new Go or npm dependencies;
  - no ffmpeg on the Gemini path;
  - UI copy and server error messages in Indonesian.
- **Keys:**
  - keys are read only by the server (`s.Credential(ctx, "gemini")` and `s.Credential(ctx, "elevenlabs")`);
  - no key appears in any error message, log or file.
- **Gemini API** (per spec, verified 2026-11-24):
  - `POST {base}/v1beta/interactions`, header `x-goog-api-key`;
  - the base defaults to `https://generativelanguage.googleapis.com`, and tests use `Config.GeminiBaseURL`;
  - body:
    - `{"model": M, "input": [{"type":"user_input","content":[{"type":"text","text":T,"annotations":[{"type":"speech_metadata","style":S}]}, …]}], "response_format":{"type":"audio"}, "generation_config":{"speech_config":[{"voice":V}]}}`;
    - one `content` item per narration line;
  - response: base64 audio at `steps[].content[].data`, a WAV (RIFF) at 24 kHz, 16-bit, mono;
  - before coding, the Task 1 implementer re-checks these shapes against https://ai.google.dev/gemini-api/docs/speech-generation (it redirects to aistudio.google.com/docs/speech-generation). Where the live doc differs, follow the doc and say so in the report.
- **Gemini voices** (exactly 30, name and description):
  - Zephyr Bright, Puck Upbeat, Charon Informative, Kore Firm, Fenrir Excitable, Leda Youthful, Orus Firm, Aoede Breezy;
  - Callirrhoe Easy-going, Autonoe Bright, Enceladus Breathy, Iapetus Clear, Umbriel Easy-going, Algieba Smooth;
  - Despina Smooth, Erinome Clear, Algenib Gravelly, Rasalgethi Informative, Laomedeia Upbeat, Achernar Soft;
  - Alnilam Firm, Schedar Even, Gacrux Mature, Pulcherrima Forward, Achird Friendly, Zubenelgenubi Casual;
  - Vindemiatrix Gentle, Sadachbia Lively, Sadaltager Knowledgeable, Sulafat Warm.
- **Allowed tags (exactly):** `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`, `<chuckle>`, `<sigh>`, `<gasp>`.
- **Settings:**
  - new key `tts.gemini.model`, default `gemini-3.8-flash-tts`;
  - `tts.model` stays the ElevenLabs model and `stt.model` stays the Scribe model (default `scribe_v2`).
- **Limits:**
  - 5,000 spoken characters per call (tags excluded);
  - the Gemini call and the Scribe call each get their own `ttsTimeout`.
- **Verify:**
  - `go vet ./...` and `go test -race ./...` before each Go commit;
  - for web changes, also `cd web && npx vitest run && npx tsc -b && npm run build`, then `git checkout web/dist/.gitkeep`.
- **Commits:**
  - messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`;
  - stage files by name;
  - never stage `.DS_Store`, `.claude/`, `.superpowers/`, `web/tsconfig.tsbuildinfo` or `.gitignore`.
- **Off limits:**
  - never touch `~/.openace`, the running `./openace serve` on 127.0.0.1:7878, or the repo-root `./openace` binary;
  - no live Gemini or ElevenLabs calls in tests (use httptest).

## Review Focus

1. **Spoken numbers.** A script that spells numbers ("dua ribu dua puluh lima") is heard by Scribe as digits ("2025"). Every script word still gets times, and the times never decrease. Test in Task 2.
2. **Several audio parts.** Gemini returns several audio parts. They become one valid WAV, not several RIFF headers glued together. Test in Task 1.
3. **Old personas.** A persona with a bare ElevenLabs ID (old data) narrates exactly as before. Test in Task 3.
4. **Missing ElevenLabs key.** With a Gemini voice and no ElevenLabs key, the call fails with the credential message before any Gemini request is made, so no quota is spent. Test in Task 3.
5. **`.mp3` with a Gemini voice.** An agent passes `--out audio/narration.mp3` with a Gemini voice. The tool writes `audio/narration.wav`, returns that path in `out`, and records the artifact under it. Test in Task 3.

---

### Task 1: Gemini client, voice references and narration scripts (`internal/tools/tts`)

**Files:**
- Create:
  - `internal/tools/tts/voiceref.go`;
  - `internal/tools/tts/gemini.go`;
  - `internal/tools/tts/script.go`;
  - `internal/tools/tts/wav.go`.
- Test:
  - `internal/tools/tts/voiceref_test.go`;
  - `internal/tools/tts/gemini_test.go`;
  - `internal/tools/tts/script_test.go`;
  - `internal/tools/tts/wav_test.go`.

**Interfaces — Produces:**
- **Voice references** (`voiceref.go`):
  - `type Provider string` with `ProviderElevenLabs = "elevenlabs"` and `ProviderGemini = "gemini"`;
  - `type VoiceRef struct{ Provider Provider; Voice string }`;
  - `func ParseVoiceRef(s string) (VoiceRef, error)`:
    - trims `s`;
    - `gemini:<name>` gives the Gemini provider with the canonical name, matched case-insensitively against the 30 voices. An unknown name gives `InputError{"suara Gemini tidak dikenal: <name>"}`;
    - `elevenlabs:<id>` or a bare string gives ElevenLabs with that ID;
    - `""` gives a zero VoiceRef and no error;
  - `func (r VoiceRef) String() string` returns `gemini:Kore` or the bare ElevenLabs ID.
- **Gemini voices:**
  - `type GeminiVoice struct{ Name, Description string }`;
  - `var GeminiVoices = []GeminiVoice{…}`: the 30 voices from Global Constraints, in that order;
  - `type InputError struct{ Msg string }` implements `error`, for caller mistakes. Task 3 maps it to 400. If the package already has an equivalent, reuse it.
- **Narration scripts** (`script.go`):
  - `type ScriptLine struct{ Text, Style string }`;
  - `type Script struct{ Style string; Lines []ScriptLine }`, JSON `{"style","lines":[{"text","style"}]}`;
  - `func ParseScriptJSON(b []byte) (Script, error)`: needs at least one line and non-empty line texts, and `style` must be present (it may be empty only for scripts built from `.txt`). A bad shape gives an `InputError`;
  - `func ScriptFromText(s string) Script`: one line per non-empty line, no styles;
  - `func CheckTags(sc Script) error`: any `<…>` that is not one of the 7 allowed tags gives `InputError{"tag tidak dikenal: <x>"}`;
  - `func SpokenText(line string) string`: removes the allowed tags and collapses whitespace;
  - `func (sc Script) Spoken() []string` gives the spoken text of each line;
  - `func (sc Script) SpokenLen() int` counts runes;
  - `func MatchesText(sc Script, txt string) (int, bool)`: compares `Spoken()` with the non-empty lines of `txt`, both whitespace-collapsed, and returns the first differing 1-based line number. Comparison is exact apart from whitespace.
- **Gemini client** (`gemini.go`):
  - `type GeminiClient struct{ BaseURL string; HTTP *http.Client }`; the zero value works;
  - `func (c *GeminiClient) Speak(ctx context.Context, key, model, voice string, sc Script) ([]byte, error)`. It returns one WAV:
    - each line's style is `sc.Style` and `line.Style` joined by `"; "`, with empty parts left out. An empty result omits the annotation;
    - several audio items in the response are decoded and their PCM concatenated under one header taken from the first item's format;
    - no audio gives `ErrNoAudio`.
  - Errors use the package's `APIError`:
    - 401 or 403 gives `kunci Gemini ditolak`;
    - other statuses give `Gemini: <status> <detail>` (detail truncated like ElevenLabs);
    - the key is scrubbed.
- **WAV helpers** (`wav.go`):
  - `func WAVDuration(b []byte) (float64, error)`;
  - `func joinWAV(parts [][]byte) ([]byte, error)`, unexported. Formats must agree (same sample rate, channels and bits). A mismatch gives an error.

- [ ] **Step 1: Failing tests.**
  - **voiceref:**
    - `"gemini:kore"` gives `{gemini, "Kore"}` and String `"gemini:Kore"`;
    - `"gemini:Nope"` gives the error text `suara Gemini tidak dikenal: Nope`;
    - `"abc123"` and `"elevenlabs:abc123"` both give `{elevenlabs, "abc123"}` and String `"abc123"`;
    - `""` gives zero;
    - `len(GeminiVoices) == 30`, and Kore's description is `Firm`.
  - **script:**
    - JSON round trip;
    - a missing `lines` gives an error;
    - `<laugh>` passes, and `<excited>` gives `tag tidak dikenal: <excited>`;
    - `SpokenText("Tahukah kamu <short pause> bahwa")` is `"Tahukah kamu bahwa"`;
    - `MatchesText` gives `(2,false)` when line 2 differs, and `(0,true)` when only whitespace differs;
    - `SpokenLen` excludes tags.
  - **gemini** (httptest):
    - the request has path `/v1beta/interactions` and header `x-goog-api-key: k`;
    - the body has `model`, one `content` item per line with style `"hangat; tegas"` for base "hangat" plus line "tegas", `response_format.type == "audio"` and `speech_config[0].voice == "Kore"`;
    - a single-WAV response returns the same bytes;
    - two WAV parts return one WAV whose duration is the sum;
    - 401 gives `kunci Gemini ditolak`;
    - a 500 body echoing the key does not contain the key;
    - a response with no audio gives `ErrNoAudio`.
  - **wav:** a 1-second 24 kHz mono 16-bit WAV built in the test reports 1.0. A truncated header gives an error.
- [ ] **Step 2: Run** `go test ./internal/tools/tts/`. Expect FAIL.
- [ ] **Step 3: Implement** the four files.
- [ ] **Step 4: Run** `go test ./internal/tools/tts/`. Expect PASS. The existing ElevenLabs tests stay green.
- [ ] **Step 5: Commit** `feat: Gemini TTS client, voice references and narration scripts`.

### Task 2: Lay Scribe timings onto script words (`internal/tools/tts`)

**Files:**
- Create: `internal/tools/tts/match.go`.
- Test: `internal/tools/tts/match_test.go`.

**Interfaces:**
- Consumes: `stt.Word{Text string; Start, End float64}` from `internal/tools/stt`. Take a plain slice of `Word` (this package's type) so `tts` does not import `stt`; Task 3 converts.
- Produces: `func MatchWords(script []string, heard []Word, duration float64) []Word`.
  - It returns exactly `len(script)` words, in order, with `Text` set to the script word.
  - Times never decrease (`Start ≤ End`, and `End[i] ≤ Start[i+1]`).
  - The last `End` is at most `duration`.
  - Unmatched script words get times interpolated between their matched neighbours. At the edges they use 0 or `duration`.
  - With an empty `heard`, the words are spread evenly over `duration`.

**Approach:**
- Normalise both sides: lowercase, strip punctuation, and map digits to nothing special.
- Align the sequences with an edit-distance (Needleman–Wunsch style) alignment. A token pair counts as a match when the normalised strings are equal or one is a prefix of the other with length ≥ 3.
- Many-to-one cases (a run of script words against one heard number) share that heard word's span, split evenly.

- [ ] **Step 1: Failing tests** (table):
  - **Identical words:** the times are copied.
  - **Punctuation and case** ("Halo," against "halo"): matched.
  - **Spoken number:** `["dua","ribu","dua","puluh","lima","orang"]` against `[{2025,1.0,2.0},{orang,2.1,2.5}]` gives 6 words. The first five lie within [1.0,2.0] and do not decrease, and "orang" is [2.1,2.5].
  - **Missing heard word:** interpolated between neighbours.
  - **Extra heard word:** ignored.
  - **Empty `heard`:** words spread evenly, the last `End == duration`.
  - **Heard end past `duration`:** clamped to `duration`.
  - **Property check over every case:** the length equals the script length, and the times do not decrease.
- [ ] **Step 2: Run** `go test ./internal/tools/tts/ -run MatchWords`. Expect FAIL.
- [ ] **Step 3: Implement** `MatchWords`.
- [ ] **Step 4: Run** it again. Expect PASS.
- [ ] **Step 5: Commit** `feat: match Scribe word timings to the narration script`.

### Task 3: Server — Gemini path for `openace tts`, voices route, settings

**Files:**
- Modify:
  - `internal/server/tools_tts.go`;
  - `internal/server/credentials_api.go` (add `tts.gemini.model` to `settingKeys`);
  - `internal/agentcli/agentcli.go` (usage text: `--voice <suara>`).
- Test: `internal/server/tools_tts_test.go` (extend), plus `internal/agentcli` if it asserts the usage text.

**Interfaces:**
- Consumes:
  - Task 1: `ParseVoiceRef`, `GeminiVoices`, `ParseScriptJSON`, `ScriptFromText`, `CheckTags`, `MatchesText`, `GeminiClient.Speak`, `WAVDuration`, `InputError`;
  - Task 2: `MatchWords`;
  - existing: `s.sttClient().Transcribe(ctx, key, model, lang, file)`.
- Produces:
  - `runTTS` dispatches on `ParseVoiceRef(voice)`. An empty `voice` uses `tts.voice`, as now.
  - **ElevenLabs:** unchanged, apart from the output extension rule below.
  - **Gemini:**
    - Input: `.json` goes to `ParseScriptJSON`. Anything else goes to `ScriptFromText(readNarration…)`.
    - Validation, all before any provider call or folder creation:
      - `CheckTags`;
      - `SpokenLen() ≤ 5000`, otherwise `errTextLong`;
      - if the input is `.json` and the sibling `narration.txt` exists in the same folder, `MatchesText` must hold. Otherwise 400 `narration.json tidak sama dengan narration.txt (baris N)`;
      - both keys are present (`gemini`, then `elevenlabs`), otherwise the credential `badInput`.
    - Calls:
      - model from `tts.gemini.model`, defaulting to `gemini-3.8-flash-tts`;
      - `GeminiClient{BaseURL: s.cfg.GeminiBaseURL}.Speak`;
      - the WAV is written to a temp file from `os.MkdirTemp`, outside the production, and removed afterwards;
      - Scribe runs with `stt.model` (default `sttDefaultModel`) and lang `p.Language`, or `"id"` when empty;
      - `MatchWords(words of SpokenText of all lines split on whitespace, heard, WAVDuration)`.
    - Alignment file: `{"words": [...], "characters": {"source":"scribe","words":[{"text","start","end"}…]}}`.
    - Writes: the WAV plus the alignment, atomic as now, with artifacts `audio` and `alignment` recorded.
    - `seconds` is the WAV duration.
    - Errors:
      - a Gemini `APIError` maps like `ttsError`;
      - a Scribe failure maps with the existing STT error mapping;
      - a timeout gives `errToolTimeout`;
      - nothing is written on any failure.
  - **Output extension rule (both providers):**
    - `--out` must end in `.mp3` or `.wav`, otherwise 400 `--out harus berakhiran .mp3 atau .wav`;
    - if the extension does not match the provider (ElevenLabs `.mp3`, Gemini `.wav`), the extension is swapped before the output checks;
    - the swapped path is what is checked, written, recorded and returned in `out`;
    - the "same as `--in`" and alignment checks use the swapped path.
  - **`GET /api/tts/voices`** returns `{"voices": [...], "elevenlabs": "ok"|"nokey"|"failed"}`:
    - each voice is `{id,name,labels,provider}`;
    - the Gemini voices come first, as `{id:"gemini:<Name>", name:<Name>, labels:{"description":<Description>}, provider:"gemini"}`;
    - then the ElevenLabs voices, with `provider:"elevenlabs"`;
    - status is always 200, unless secrets are disabled, which keeps today's behaviour.
  - **`openace tts voices`** (agent tool `tts-voices`) returns the Gemini voices plus the ElevenLabs voices. With no ElevenLabs key it returns only the Gemini voices and no error. The CLI print format stays the same.

- [ ] **Step 1: Failing tests.** Use httptest fakes for Gemini (via `Config.GeminiBaseURL`) and ElevenLabs TTS (via `TTSBaseURL`). For Scribe, inject `Config.STT = &stt.Client{BaseURL: fake.URL}`, which `sttClient()` already honours. `internal/export` and the `export-package` skill have no MP3 assumption (checked), so they stay untouched. Cases:
  - **Happy path:** `.json` script with voice `gemini:Kore` gives `audio/narration.wav` and `alignment.json`:
    - words equal the script words without tags;
    - times do not decrease;
    - `seconds` equals the WAV duration;
    - both artifacts are recorded;
    - the Gemini request carries the styles.
  - **Extension swap (Review Focus 5):** `--out audio/narration.mp3` with a Gemini voice gives `out == "audio/narration.wav"`, the file exists, and `audio/narration.mp3` does not.
  - **Missing ElevenLabs key (Review Focus 4):** with a Gemini voice, you get 400 with the credential message, and the fake Gemini server got 0 requests.
  - **Unknown tag:** 400 and nothing written.
  - **Mismatch with `narration.txt`:** 400 `narration.json tidak sama dengan narration.txt (baris 2)`.
  - **Too long:** a `.txt` input with a Gemini voice and more than 5,000 spoken characters gives 400.
  - **Scribe 500:** nothing written, and the error carries no key.
  - **Old voice (Review Focus 3):** a bare ElevenLabs ID still hits the ElevenLabs fake with today's request, and writes `.mp3`. Existing tests stay green.
  - **Bad extension:** `--out x.ogg` gives 400.
  - **Voices route:**
    - no ElevenLabs key gives 200 with the 30 Gemini voices and `elevenlabs:"nokey"`;
    - an ElevenLabs 500 gives 200 with the Gemini voices and `"failed"`;
    - a working key gives both lists.
  - **Settings:** `PUT /api/settings` accepts `tts.gemini.model`.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'TTS|Voices|Settings'`. Expect FAIL.
- [ ] **Step 3: Implement.** Keep the ElevenLabs code path's behaviour unchanged.
- [ ] **Step 4: Verify** per Global Constraints.
- [ ] **Step 5: Commit** `feat: narrate with Gemini voices through openace tts`.

### Task 4: Brief, Narrator role and skills

**Files:**
- Modify:
  - `internal/server/titlevideo.go`;
  - `internal/catalog/roles.go`;
  - `internal/skills/builtin/title-narration/SKILL.md`;
  - `internal/skills/builtin/narration-tts/SKILL.md`;
  - `internal/skills/builtin/motion-animation/SKILL.md`;
  - `internal/skills/builtin/remotion-composition/SKILL.md`;
  - `internal/skills/upgrade.go` (`oldBuiltinSkills`).
- Test:
  - `internal/server/titlevideo_test.go`;
  - `internal/catalog/library_test.go` (`TestUpgradeEveryOldBuiltinRole` already covers the new old-version entry);
  - `internal/skills` content test.

**Interfaces:**
- Consumes: `tts.ParseVoiceRef` from Task 1.
- Produces:
  - **Brief:**
    - `writeTitleVideoBrief` writes the **resolved** reference to `brief/voice.txt`: the persona's voice, else `tts.voice`, normalised with `VoiceRef.String()`;
    - title-video creation returns 400 with the `InputError` text when that reference is a Gemini voice with an unknown name;
    - the existing "no voice at all" 400 stays.
  - **Narrator role:** `Outputs` becomes `[]string{"audio/alignment.json"}`. The Instructions also gain "Untuk suara Gemini, ikuti skill narration-tts: naskah bergaya `script/narration.json`, audio `.wav`.". The current narrator Role value is appended to `oldBuiltinRoles` before it is changed.
  - **Skill text** (Indonesian), per the spec sections "Naskah ekspresif" and "Narrator":
    - **`title-narration`:**
      - when `brief/voice.txt` starts with `gemini:`, also write `script/narration.json`;
      - give the JSON example from the spec;
      - the base style comes from the persona's tone, and a line style is used only where the emotion changes;
      - list the 7 tags verbatim, about one tag per sentence at most;
      - styles are short (≤ 8 kata);
      - `lines[].text` without tags must equal `script/narration.txt` line by line;
      - word counts come from `narration.txt`.
    - **`narration-tts`:**
      - read `brief/voice.txt`;
      - for a Gemini voice run `"$OPENACE_BIN" tts --in script/narration.json --out audio/narration.wav --alignment audio/alignment.json --voice $(cat brief/voice.txt)`;
      - take the audio path from the tool's `out`;
      - add the three fallbacks from the spec;
      - the command may take up to 4 minutes (timeout Bash 660000 ms stays, and add "sampai 4 menit");
      - the duration check refers to "file audio narasi (`.mp3` atau `.wav`)".
    - **`motion-animation` and `remotion-composition`:** the `"audio":"audio/narration.mp3"` examples say to use the narration audio file that exists (`audio/narration.mp3` atau `audio/narration.wav`).
  - **Skill hashes:** each changed SKILL.md's current sha256 is added to `oldBuiltinSkills` before editing, with a comment naming this change.

- [ ] **Step 1: Failing tests.**
  - **Title video:**
    - a persona without a voice, with `tts.voice = "gemini:kore"`, gives `brief/voice.txt` equal to `gemini:Kore`;
    - a persona with an ElevenLabs ID writes that ID;
    - a persona with voice `gemini:Nope` gives 400 `suara Gemini tidak dikenal: Nope`.
  - **Skills content test** asserts these substrings:
    - `title-narration`: `script/narration.json`, `<short pause>`, `<gasp>`, `gemini:`;
    - `narration-tts`: `audio/narration.wav`, `script/narration.json`, `sampai 4 menit`;
    - `motion-animation` and `remotion-composition`: `audio/narration.wav`.
  - **Catalog:** `FindRole("narrator").Outputs` equals `["audio/alignment.json"]`.
- [ ] **Step 2: Run** `go test ./internal/server/ ./internal/catalog/ ./internal/skills/ -run 'TitleVideo|Upgrade|Skill|Role'`. Expect FAIL.
- [ ] **Step 3: Implement.** Record the hashes first (`shasum -a 256 …`), then edit.
- [ ] **Step 4: Verify** per Global Constraints.
- [ ] **Step 5: Commit** `feat: Gemini voices in the brief, Narrator role and narration skills`.

### Task 5: Web voice pickers and settings

**Files:**
- Create:
  - `web/src/voices.ts`;
  - `web/src/voices.test.ts`;
  - `web/src/components/VoicePicker.tsx`.
- Modify:
  - `web/src/api.ts` (`TTSVoice` gains `provider: "gemini" | "elevenlabs"`; `listTTSVoices` returns `{voices: TTSVoice[]; elevenlabs: "ok" | "nokey" | "failed"}`);
  - `web/src/components/persona/PersonaEditor.tsx`;
  - `web/src/components/ToolSettings.tsx`.

**Interfaces:**
- Consumes: the Task 3 route shape.
- Produces:
  - `voiceGroups(voices: TTSVoice[]): { gemini: {value: string; label: string}[]; elevenlabs: {value: string; label: string}[] }`. Gemini labels are `"Kore · Firm"` (name, `" · "`, description). ElevenLabs labels are the voice name.
  - `voiceLabel(ref: string, voices: TTSVoice[]): string`:
    - a `gemini:<Name>` that is listed shows its label;
    - an unlisted reference shows the raw string;
    - `""` shows `(suara default)`.
  - `VoicePicker({value, onChange, allowDefault, id})`:
    - one Select with two groups, headed "Gemini" and "ElevenLabs";
    - `(suara default)` appears only when `allowDefault`;
    - a stored value not in the lists stays selectable;
    - when `elevenlabs` is `nokey` it shows "Isi kunci ElevenLabs di halaman Agent", and when `failed` it shows "Daftar suara ElevenLabs gagal dimuat; suara yang tersimpan tetap dipakai.";
    - the Gemini group is always usable.
  - **PersonaEditor** uses `VoicePicker` with `allowDefault`, replacing the inline select and its `voicesError` logic.
  - **ToolSettings "Suara narasi":**
    - "Voice default (ID)" becomes `VoicePicker` (no default option), labelled "Suara default";
    - "Model TTS" becomes "Model TTS ElevenLabs";
    - a new input "Model TTS Gemini" bound to `tts.gemini.model`, with placeholder `gemini-3.8-flash-tts`;
    - save sends all four keys.

- [ ] **Step 1: Failing tests** in `voices.test.ts`:
  - grouping order and labels (`"Kore · Firm"`);
  - `voiceLabel` for a listed Gemini voice, an unknown ElevenLabs ID, and `""`.
- [ ] **Step 2: Run** `cd web && npx vitest run src/voices`. Expect FAIL.
- [ ] **Step 3: Implement** the helper, the component and the two screens.
- [ ] **Step 4: Verify** per Global Constraints (vitest, tsc, build, restore `.gitkeep`).
- [ ] **Step 5: Commit** `feat: pick Gemini or ElevenLabs voices in personas and settings`.

### Task 6: README and end-to-end check

**Files:**
- Modify: `README.md`, the TTS section and the Persona / settings mentions.

- [ ] **Step 1: README** (Indonesian):
  - the voice reference format;
  - the two providers;
  - `tts.gemini.model`;
  - that the ElevenLabs key is still needed for timestamps with Gemini;
  - WAV output and the extension swap;
  - `script/narration.json` with styles and the 7 tags;
  - that an owner-edited Narrator role is not upgraded.
- [ ] **Step 2: Offline end-to-end** (controller, temp home behind a short symlink, port 7879):
  - set `tts.voice` to `gemini:Kore` in a fresh home;
  - check that the Persona form and the Agent settings show both groups;
  - check that a Title to Video production writes `brief/voice.txt = gemini:Kore`.
- [ ] **Step 3: Live check**, only after the owner approves the API quota:
  - one real Gemini narration from a short `narration.json`;
  - listen to it, and check that `alignment.json` words equal the script and the times increase.
- [ ] **Step 4: Commit** `docs: Gemini narration voices in README`.
