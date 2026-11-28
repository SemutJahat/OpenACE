# Gemini 3.5 Transcribe instead of ElevenLabs Scribe; ElevenLabs removed

Date: 2026-11-27. Status: approved by the owner (short design, in chat).

## Why

ElevenLabs is now used only for transcription (Scribe word timings). Every
persona and the default voice already use Gemini voices. The owner wants
ElevenLabs gone and transcription done by `gemini-3.5-transcribe`, so a
single Gemini key covers voice, timings and images. It also prepares
project A (several accounts with failover), which then only needs Gemini
and OpenAI.

## Goals

- Transcription (word timings) through `gemini-3.5-transcribe`, with the
  Gemini key, for: `openace tts` with a Gemini voice (timings laid onto the
  script by `tts.MatchWords`), `openace transcribe`, and `fetch` for videos
  without subtitles.
- ElevenLabs removed everywhere: TTS path, Scribe client, voice list group,
  key provider, Setup step text, schedule and title-to-video key checks,
  skill text, README.
- No change to `alignment.json`, the storyboard, or the Animator.

## Non-goals

- New voices or TTS changes beyond dropping ElevenLabs.
- Multi-account keys (project A) and agent CLI accounts (project B).

## Approach

One sensible way: call `gemini-3.5-transcribe` through the Interactions API
(already used by Gemini TTS) with word timestamps. Asking a general Gemini
model to guess timestamps in a prompt was rejected: not reliable enough for
subtitles.

## Design

### Gemini transcription client (`internal/tools/stt`)

Replace the Scribe client with a Gemini one, keeping the package's result
types (`Word`, `Result`, `Segment`, the segment grouping) so callers change
little.

- `POST {base}/v1beta/interactions`, header `x-goog-api-key`.
- Body (assembled from the documented fields):
  ```json
  {"model":"models/gemini-3.5-transcribe",
   "input":[{"type":"audio","data":"<base64>","mime_type":"audio/mpeg"}],
   "generation_config":{"transcription_config":{
     "language_codes":["id-ID"],
     "mode":{"type":"verbatim","timestamp_granularities":["word"]}}}}
  ```
  `language_codes` is left out when the language is unknown (auto-detect).
- Response: `steps[]` with `type == "model_output"`, `content[]` with
  `type == "text"`, `text`, and `annotations[]`; word entries are
  annotations of `type == "word_info"` with `text`, `start_offset`,
  `end_offset` as strings like `"0.100s"` (decimal seconds). `speaker` is
  optional and ignored. The parser should be tolerant: offsets given as
  numbers are accepted too.
- If the response has text but no `word_info`, it is an error ("no word
  timings"), not a silent success.
- Audio is sent inline as base64. The MIME type comes from the extension
  (`.mp3` → `audio/mpeg`, `.wav` → `audio/wav`, `.m4a` → `audio/mp4`, etc.).
  A file too large for an inline request (builder picks the cap, around
  15 MB) gets a clear error; the Files API upload is not built now.
- Audio longer than 30 minutes is silently truncated by the API; `fetch`
  and `transcribe` should refuse audio over 30 minutes up front when the
  duration is known.
- Errors keep today's style (key masked, typed with the HTTP status) so
  project A can classify 429 / quota / refused without reworking them.
- Model from setting `stt.model`; empty means `gemini-3.5-transcribe`.

### Language mapping

Production / `--lang` codes are two-letter (`id`, `en`, ...). Map to the
BCP-47 code the model expects (`id` → `id-ID`, `en` → `en-US`, and so on for
the languages OpenACE offers). An unknown code means auto-detect. A full
code passed in (`pt-BR`) is used as is.

### Server

- `tools_tts_gemini.go`: the timing step calls Gemini Transcribe with the
  Gemini key. The ElevenLabs key requirement disappears.
- `tools_transcribe.go`, `tools_fetch.go`: Gemini key; "no key" messages
  name Gemini.
- `tools_tts.go`: the ElevenLabs TTS path is removed. `tts.ParseVoiceRef`
  accepts only `gemini:<Name>`; anything else is an input error:
  `ElevenLabs voices are no longer supported; pick a Gemini voice`.
- `GET /api/tts/voices`: Gemini voices only; the `elevenlabs` status field
  is dropped (the web client is updated in the same change).
- `credentialProviders`: `gemini`, `openai`.
- `settingKeys`: `tts.model` removed.
- `schedule_blocks.go`, `titlevideo.go`, setup status: check the Gemini key
  where they checked ElevenLabs.
- Anything else found by grepping `elevenlabs|ElevenLabs|scribe|Scribe`
  (events, term, agentcli, session, catalog prompt, render setup) is
  updated or removed. `Scribe` survives only in old docs.

### Migration (appended at the end of `migrations`)

```sql
DELETE FROM credentials WHERE provider = 'elevenlabs';
DELETE FROM settings WHERE key = 'tts.model';
UPDATE settings SET value = '' WHERE key = 'stt.model' AND value LIKE 'scribe%';
```

The stored ElevenLabs key is deleted permanently; the owner asked for it.

### Web

- Service keys and Setup: no ElevenLabs row.
- Voice tab: no ElevenLabs TTS model input; the speech-to-text model input
  shows the placeholder `gemini-3.5-transcribe`.
- `VoicePicker`, `voices.ts`, `PersonaEditor`: Gemini group only, no
  ElevenLabs status messages. A stored non-Gemini value stays visible so the
  owner can see and replace it.
- Other mentions (progress text, board, prereqs) updated.

### Skills and docs

- `narration-tts` skill: Gemini voices only, output always `.wav`.
- Check the skills upgrade path (`internal/skills/upgrade.go`) so installed
  copies of the changed skill get the new text the usual way.
- README: Gemini key covers voice, timings and images; ElevenLabs gone.

## Tests (fake servers)

- `stt`: request shape (model, inline audio, language code, word
  granularity), parsing of `word_info` offsets (`"0.100s"`), no word timings
  → error, error mapping with the key masked (401/403, 429, 400), language
  mapping.
- Server: Gemini TTS end to end with a fake Gemini that serves both TTS and
  transcription, producing `alignment.json`; `transcribe` and `fetch` STT
  with the Gemini key; missing Gemini key messages; a non-Gemini voice
  refused.
- Migration: an `elevenlabs` credential and `tts.model` setting are gone,
  `stt.model` = `scribe_v2` becomes empty, YouTube and Gemini rows untouched.
- Web: vitest for voice grouping and the credentials list without
  ElevenLabs.

## Left to the builder

Exact inline size cap, the language table, error wording beyond the lines
above, and how much of the old Scribe code is reused for segment grouping.
