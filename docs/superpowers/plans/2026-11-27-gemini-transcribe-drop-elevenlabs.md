# Gemini Transcribe instead of Scribe; ElevenLabs removed: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Word timings come from `gemini-3.5-transcribe` with the Gemini key, and every trace of ElevenLabs (TTS, Scribe, key, UI, skill text) is gone.

**Architecture:** `internal/tools/stt` keeps its public shape (`Client`, `Transcribe`, `Result`, `Word`, `Segments`) but talks to the Gemini Interactions API, so server call sites mostly swap the key provider. The ElevenLabs TTS path, voice list and key provider are deleted; voice references accept only `gemini:<Name>`. One appended migration deletes the stored ElevenLabs key and stale settings.

**Tech Stack:** Go (net/http, httptest), SQLite migrations, React + Vite + shadcn, vitest.

**Spec:** `docs/superpowers/specs/2026-11-27-gemini-transcribe-drop-elevenlabs-design.md`

## Global Constraints

- No new dependencies (Go or npm).
- New user-facing text in English.
- Migration appended at the end of `migrations` in `internal/store/store.go`; existing migrations untouched.
- Keys never in UI, events, logs or errors; mask with `***` as the existing code does.
- Commits: conventional commits in English, ending `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`. After `npm run build`, run `git checkout web/dist/.gitkeep`.
- Transcribe model default: `gemini-3.5-transcribe`, from setting `stt.model` when non-empty.
- Endpoint: `POST {base}/v1beta/interactions`, header `x-goog-api-key`; base default `https://generativelanguage.googleapis.com`.
- Exact copy:
  - non-Gemini voice: `ElevenLabs voices are no longer supported; pick a Gemini voice`
  - fetch without captions or key: `this video has no subtitles and the Gemini key is not set for transcription`
  - missing word timings: `transcription failed: no word timings in the answer`
  - audio too big: `transcription failed: the audio is too large to send (over 14 MB)`

## Review Focus

1. Gemini answers text but no `word_info` annotations (timestamps silently off) → must be an error, never an empty alignment. Test in Task 1.
2. Offsets in another format (`"1.5s"`, `"12s"`, a JSON number) → parsed, not zeroed. Test in Task 1.
3. A 20-minute fetched audio (~19 MB MP3) → compacted before sending, not refused. Test in Task 3.
4. A 5-minute Gemini TTS WAV (~14.4 MB) for timings → downsampled before sending. Test in Task 3.
5. An old production whose `brief/voice.txt` holds an ElevenLabs id → clear 400 with the exact copy, nothing written. Test in Task 4.

---

### Task 1: Gemini transcription client (`internal/tools/stt`)

**Files:**
- Delete: `internal/tools/stt/scribe.go`, replace with `internal/tools/stt/transcribe.go` (keep `Segments` and its constants; move them to `segments.go` if that reads better).
- Create: `internal/tools/stt/lang.go`
- Test: `internal/tools/stt/transcribe_test.go` (replace `scribe_test.go`; keep the `Segments` tests).

**Interfaces — Produces:**
- `const DefaultBaseURL = "https://generativelanguage.googleapis.com"`, `const DefaultModel = "gemini-3.5-transcribe"`, `const MaxInlineAudio = 14 << 20`.
- `type Client struct{ BaseURL string; HTTP *http.Client }` (unchanged).
- `func (c *Client) Transcribe(ctx context.Context, key, model, lang, file string) (Result, error)` (unchanged signature). `model == ""` means `DefaultModel`. `lang` goes through `LanguageCode`; `""` result means leave `language_codes` out.
- `type APIError struct{ Status int; Reason string }` with `Error() string`; `Reason` is the provider's `error.status` or details reason (e.g. `RESOURCE_EXHAUSTED`, `API_KEY_INVALID`). Messages: 401/403 or 400 `API_KEY_INVALID` → `the Gemini key was refused`; others `transcription failed: <status> <message>` with the key masked, 200 runes max.
- `var ErrAudioTooLarge` (its message is the exact copy above); returned before any request when the file is larger than `MaxInlineAudio`.
- `func LanguageCode(lang string) string`: `""` → `""`; contains `-` → as is; two-letter known → BCP-47 (`id`→`id-ID`, `en`→`en-US`, `ms`→`ms-MY`, `jv`→`jv-ID`, `su`→`su-ID`, `ja`→`ja-JP`, `ko`→`ko-KR`, `zh`→`cmn-Hans-CN`, `es`→`es-ES`, `pt`→`pt-BR`, `fr`→`fr-FR`, `de`→`de-DE`, `ar`→`ar-SA`, `hi`→`hi-IN`, `th`→`th-TH`, `vi`→`vi-VN`); unknown → `""`.
- `Result.Language`: the answer's language code when present (accept `language_code` or `language` at the top level), else `""`.

- [ ] **Step 1: Write failing tests** in `transcribe_test.go` against an `httptest` server:
  - `TestTranscribeRequest`: path `/v1beta/interactions`, header `x-goog-api-key` = key, body has `model == "models/gemini-3.5-transcribe"` (when model `""`), one `input` item `{type:"audio", mime_type:"audio/mpeg", data: base64(file)}` for `a.mp3` (`audio/wav` for `.wav`), `generation_config.transcription_config.mode == {type:"verbatim", timestamp_granularities:["word"]}`, `language_codes == ["id-ID"]` for lang `id`, and no `language_codes` key for lang `""`.
  - `TestTranscribeParsesWords`: answer
    `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"Halo semua","annotations":[{"type":"word_info","text":"Halo","start_offset":"0.100s","end_offset":"0.400s"},{"type":"word_info","text":"semua","start_offset":"1.5s","end_offset":2}]}]}]}`
    gives `[]Word{{"Halo",0.1,0.4},{"semua",1.5,2}}`. Steps of other types and non-`word_info` annotations are ignored.
  - `TestTranscribeNoWordTimings`: text with no `word_info` → error equal to `transcription failed: no word timings in the answer`.
  - `TestTranscribeErrors` (table, key `SECRETKEY` echoed in bodies): 401 → `the Gemini key was refused`; 400 with `details[].reason == "API_KEY_INVALID"` → refused; 429 `{"error":{"status":"RESOURCE_EXHAUSTED","message":"quota SECRETKEY"}}` → `*APIError{Status:429, Reason:"RESOURCE_EXHAUSTED"}` whose message contains `***` and not `SECRETKEY`; 500 → `transcription failed: 500 ...`.
  - `TestTranscribeTooLarge`: a file of `MaxInlineAudio+1` bytes → `errors.Is(err, ErrAudioTooLarge)` and the server is never called.
  - `TestLanguageCode`: the table above plus `"pt-BR"`→`"pt-BR"`, `"xx"`→`""`.
- [ ] **Step 2: Run** `go test ./internal/tools/stt/`. Expect FAIL (undefined names / Scribe request shape).
- [ ] **Step 3: Implement** `transcribe.go` and `lang.go`. Offsets parse from a JSON string with an optional trailing `s` or from a JSON number (use `json.RawMessage`). Read at most 64 MB of the answer.
- [ ] **Step 4: Run** `go test ./internal/tools/stt/`. Expect PASS.
- [ ] **Step 5: Commit** `feat(stt): transcribe with Gemini 3.5 Transcribe instead of Scribe`.

### Task 2: Drop the ElevenLabs client and voices (`internal/tools/tts`)

**Files:**
- Delete: `internal/tools/tts/elevenlabs.go`, `internal/tools/tts/elevenlabs_test.go`.
- Create: `internal/tools/tts/errors.go` (keeps `APIError`, `truncate` and anything else `gemini.go`/`match.go` still use from the deleted file, including the `Word` type).
- Modify: `internal/tools/tts/voiceref.go`, `voiceref_test.go`, `wav.go`, `wav_test.go`; comments in `match.go` (say "the transcription" instead of Scribe).

**Interfaces — Produces:**
- `ProviderElevenLabs` removed. `ParseVoiceRef(s)`: `""` → zero ref; `gemini:<Name>` as today; anything else → `InputError{"ElevenLabs voices are no longer supported; pick a Gemini voice"}`.
- `func HalveWAVRate(wav []byte) ([]byte, error)` in `wav.go`: for 16-bit PCM mono WAV, returns a WAV at half the sample rate (average each pair of samples), header sizes and rate updated; other formats → error.

- [ ] **Step 1: Failing tests:** `TestParseVoiceRef` updated (`"abc123"` and `"elevenlabs:abc"` → `InputError` with the exact copy); `TestHalveWAVRate`: a 24 kHz WAV of 4 samples `[0,100,200,300]` → 12 kHz WAV with samples `[50,250]`, `WAVDuration` unchanged.
- [ ] **Step 2: Run** `go test ./internal/tools/tts/`. Expect FAIL.
- [ ] **Step 3: Implement**; delete the ElevenLabs files; `go build ./...` will now fail in `internal/server` — that is fixed in Tasks 3 and 4, so commit this task together with Task 4 if the build must stay green between commits (preferred: do Tasks 2–4 on the branch, commit each, and only require `go test ./internal/tools/...` to pass at the Task 2 commit).
- [ ] **Step 4: Run** `go test ./internal/tools/tts/`. Expect PASS.
- [ ] **Step 5: Commit** `refactor(tts): remove the ElevenLabs client; Gemini voices only`.

### Task 3: Server transcription on the Gemini key

**Files:**
- Modify: `internal/server/server.go` (comments on `STT`; remove `TTSBaseURL`), `internal/server/tools_tts_gemini.go`, `internal/server/tools_transcribe.go`, `internal/server/tools_fetch.go`, `internal/tools/fetch/ffmpeg.go`.
- Test: `internal/server/tools_tts_gemini_test.go`, `tools_transcribe_test.go`, `tools_fetch_test.go`, `tools_detach_test.go`, `internal/tools/fetch/ffmpeg_test.go`.

**Interfaces:**
- Consumes: Task 1 `stt.Client.Transcribe`, `stt.DefaultModel`, `stt.MaxInlineAudio`, `stt.ErrAudioTooLarge`; Task 2 `tts.HalveWAVRate`.
- Produces:
  - `func (s *Server) sttClient() *stt.Client`: `s.cfg.STT` when set, else `&stt.Client{BaseURL: s.cfg.GeminiBaseURL}`.
  - `func (s *Server) transcribeWAV(ctx context.Context, key, model, lang string, wav []byte) ([]stt.Word, error)` (renamed `scribeWAV`): halves the WAV rate while it is larger than `stt.MaxInlineAudio`, then transcribes.
  - `func CompactAudio(ctx context.Context, ffmpegDir, in, out string) error` in `internal/tools/fetch/ffmpeg.go`: mono, 16 kHz, 32 kbps MP3.
  - `sttDefaultModel` removed in favour of `stt.DefaultModel`.

- [ ] **Step 1: Test helpers.** Replace `fakeScribe` (in `tools_fetch_test.go`) with `fakeTranscribe`: serves `POST /v1beta/interactions`, records keys, the decoded `model`, `language_codes`, and the decoded audio bytes; answers words `Halo`(0–0.4), `semua`(0.5–1.0), `lagi`(2.5–3.0) in the Task 1 answer shape. Replace `putElevenKey` usages with `putGeminiKey` (keep the existing Gemini key helper and constant).
- [ ] **Step 2: Update failing tests:**
  - Fetch STT (`TestFetchUsesSTTWhenNoCaptions`, `TestFetchCaptionFailureFallsBackToSTT`, and the no-key case): the Gemini key is sent; model `gemini-3.5-transcribe`; no `language_codes` without `--lang`; recorded language is `""` when the fake answers none; the no-key 400 uses the exact copy above.
  - `TestTTSGemini*`: only a Gemini key is needed (`TestTTSGeminiNeedsBothKeys` becomes "needs the Gemini key"); `alignment.json` `characters.source == "gemini"`; transcription is called with `language_codes ["id-ID"]` for a non-persona `id` production and none for a persona production.
  - New `TestTTSGeminiLargeWAVIsHalved`: fake TTS returns a WAV just over `stt.MaxInlineAudio`; the audio the transcribe fake receives is at most `stt.MaxInlineAudio` and has half the sample rate; the written narration WAV is the original.
  - New `TestFetchLargeAudioIsCompacted` (in `tools_fetch_test.go`, skipped without ffmpeg like the existing ffmpeg tests): fake yt-dlp writes an audio file over `stt.MaxInlineAudio`; the transcribe fake receives the compacted file, and `source/.../audio.mp3` stays the original.
  - `tools_transcribe_test.go`: same key/model changes; a too-large extracted file is compacted.
- [ ] **Step 3: Run** `go test ./internal/server/ -run 'TTSGemini|Fetch|Transcribe|Detach'`. Expect FAIL.
- [ ] **Step 4: Implement:** Gemini key everywhere Scribe used `elevenlabs` (`s.Credential(ctx, "gemini")`, missing → existing `badInput` style); `stt.model` empty → `stt.DefaultModel`; `alignment.json` source `"gemini"`; fetch and transcribe call `fetch.CompactAudio` into the temp folder when the audio file is larger than `stt.MaxInlineAudio`; comments no longer mention Scribe.
- [ ] **Step 5: Run** the same command. Expect PASS.
- [ ] **Step 6: Commit** `feat(server): word timings and transcripts from Gemini Transcribe`.

### Task 4: Remove the ElevenLabs paths from the server, plus the migration

**Files:**
- Modify: `internal/server/tools_tts.go`, `credentials_api.go`, `schedule_blocks.go`, `titlevideo.go`, `internal/agentcli/agentcli.go` (`--voice` help: `voice: gemini:<Name>`), `internal/store/store.go`.
- Test: `internal/server/tools_tts_test.go`, `credentials_test.go`, `schedule_test.go`, `schedule_blocks_test.go`, `titlevideo_test.go`, `productions_test.go`, `youtube_api_test.go`, `internal/store/` migration test (new `elevenlabs_migration_test.go` or the file that tests migrations today), `internal/app/main_test.go`, `internal/agentcli/agentcli_test.go` where they mention ElevenLabs.

**Interfaces — Produces:**
- `runTTS`: voice resolved as today, `tts.ParseVoiceRef`, then always `runTTSGemini`. Removed: `ttsClient`, `elevenKey`, `ttsError`, `readNarration` if now unused, `ttsDefaultModel`, `TTSBaseURL`.
- `GET /api/tts/voices` → `{"voices":[...gemini only...]}` (no `elevenlabs` field); agent `tts-voices` lists Gemini voices only.
- `credentialProviders = []string{"gemini", "openai"}`; `settingKeys` without `tts.model`.
- `scheduleGlobalBlock` and `startTitleVideo` check the `gemini` key with `errTitleVideoGemKey`; `errTitleVideoKey` removed; `resolveTitleVideoVoice` no longer re-checks the Gemini key.
- New last migration:
  ```sql
  DELETE FROM credentials WHERE provider = 'elevenlabs';
  DELETE FROM settings WHERE key = 'tts.model';
  UPDATE settings SET value = '' WHERE key = 'stt.model' AND value LIKE 'scribe%';
  ```

- [ ] **Step 1: Failing tests:**
  - `TestTTSRefusesElevenLabsVoice`: `--voice abc123` and `brief/voice.txt` = `abc123` → 400 with the exact copy, no provider call, nothing written.
  - `TestTTSVoicesGeminiOnly`: `GET /api/tts/voices` 200, 30 voices all `provider:"gemini"`, body has no `elevenlabs`.
  - Credentials: `GET /api/credentials` lists exactly `gemini`, `openai`; `PUT /api/credentials/elevenlabs` → 400.
  - Settings: `PUT /api/settings {"tts.model":"x"}` → 400.
  - Schedule / title video: no Gemini key → the blocker/400 is `the Gemini key is not set on the Agents page`; with a Gemini key and a Gemini voice nothing blocks.
  - Migration test: open a DB at the previous migration count (follow how existing store migration tests seed old data), insert `credentials` rows `elevenlabs`, `gemini`, `youtube-token`, settings `tts.model=eleven_multilingual_v2`, `stt.model=scribe_v2`; after `Open`: `elevenlabs` and `tts.model` gone, `stt.model == ""`, `gemini` and `youtube-token` byte-identical. A `stt.model` of `gemini-x` is kept.
- [ ] **Step 2: Run** `go test ./internal/...`. Expect FAIL on the new tests.
- [ ] **Step 3: Implement.** Delete the remaining ElevenLabs tests and fakes (`newFakeTTS` for ElevenLabs etc.) rather than porting them.
- [ ] **Step 4: Run** `go vet ./... && go test ./...`. Expect PASS, and `grep -rni 'elevenlabs\|scribe' internal --include='*.go'` shows only the migration's SQL and the migration test.
- [ ] **Step 5: Commit** `feat!: remove ElevenLabs; the Gemini key covers voice and timings`.

### Task 5: Web UI without ElevenLabs

**Files:**
- Modify: `web/src/api.ts` (`TTSVoice.provider: "gemini"`, voices response without `elevenlabs`, persona voice doc comment), `web/src/voices.ts`, `web/src/components/VoicePicker.tsx`, `web/src/components/ToolSettings.tsx` (`PROVIDERS` without ElevenLabs; Voice card: remove the ElevenLabs TTS model input and `tts.model` from the save; speech-to-text model placeholder `gemini-3.5-transcribe`), `web/src/pages/Setup.tsx` (`KEYS` without ElevenLabs; Gemini hint `Recommended: Gemini voices, word timings and the built-in image engine.`).
- Test: `web/src/voices.test.ts`, `web/src/api.test.ts`, any test referencing ElevenLabs.

**Interfaces — Produces:**
- `voiceGroups(voices: TTSVoice[]): { gemini: VoiceOption[] }`; `voiceLabel` unchanged in behaviour (an unlisted stored ref shows its raw string).
- `VoicePicker`: one Gemini group; a stored non-Gemini value stays selectable and is shown with the hint `ElevenLabs voices are no longer supported; pick a Gemini voice`.

- [ ] **Step 1: Failing tests:** `voices.test.ts` — groups have only `gemini`; an ElevenLabs-shaped entry is ignored; `voiceLabel("abc123", voices) === "abc123"`. `api.test.ts` — parsing the voices response without `elevenlabs`.
- [ ] **Step 2: Run** `cd web && npx vitest run src/voices.test.ts src/api.test.ts`. Expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `cd web && npx tsc -b && npx vitest run`. Expect PASS; `grep -rni elevenlabs web/src` shows only the hint copy.
- [ ] **Step 5: Commit** `feat(web): drop ElevenLabs from keys, voices and settings`.

### Task 6: Skill text, skill upgrade, README

**Files:**
- Modify: `internal/skills/builtin/narration-tts/SKILL.md` (Gemini voices only, output `audio/narration.wav`, `--voice $(cat brief/voice.txt)` always when the file is non-empty), `internal/skills/upgrade.go` or wherever previous built-in hashes live (add the current `narration-tts` hash so installed unmodified copies upgrade), `README.md` (keys section: Gemini covers voices, word timings and images; remove ElevenLabs; transcription model `gemini-3.5-transcribe`).
- Test: `internal/skills/skills_test.go` (the existing upgrade test pattern for a changed built-in).

- [ ] **Step 1: Failing test:** an installed copy equal to the old `narration-tts` text is replaced by the new text on start; a user-edited copy is kept (follow the existing upgrade test).
- [ ] **Step 2: Run** `go test ./internal/skills/`. Expect FAIL.
- [ ] **Step 3: Implement** the text and hash changes; update the README.
- [ ] **Step 4: Run** `go test ./internal/skills/ && grep -rni elevenlabs README.md internal/skills`. Expect PASS and no matches.
- [ ] **Step 5: Commit** `docs: Gemini-only narration skill and README`.

### Task 7: Full verification and browser check

- [ ] **Step 1:** `go vet ./... && go test ./...` → PASS.
- [ ] **Step 2:** `cd web && npx tsc -b && npx vitest run` → PASS.
- [ ] **Step 3:** `cd web && npm run build && cd .. && git checkout web/dist/.gitkeep`.
- [ ] **Step 4:** Run OpenACE against a temporary `OPENACE_HOME` (never the owner's `~/.openace`), open the Agents page in the built-in browser: Service keys shows Gemini and OpenAI only; Voice tab shows the Gemini voice picker and the `gemini-3.5-transcribe` placeholder; Setup keys step has no ElevenLabs row; persona editor voice picker shows only Gemini. Note anything off and fix it in the owning task's files.
