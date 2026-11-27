---
name: narration-tts
description: "Use when turning a script into narration audio (MP3 for ElevenLabs, WAV for Gemini) with per-word timestamps (alignment.json) using the openace tts command."
---
# Narration TTS

## Steps
1. See the available voices: `openace tts voices`. The columns are `voice_id`, name, label. Use the default voice if the owner names no other.
2. If `brief/item.md` exists (the Title to Video flow), the narration was already written by the Narration Writer: use `script/narration.txt` as is. If it does not exist, take the narration from `script/storyboard.json` (the `narration` field, in `id` order) and join it into `script/narration.txt`, also when that file already exists. One sentence per line.
3. Clean the text: write numbers, abbreviations, and symbols as they are spoken, in the content language (in English, `2025` becomes "twenty twenty-five" and `%` becomes "percent").
4. Read `brief/voice.txt`. Make the audio and alignment in one call:
   - ElevenLabs voice (the content does not start with `gemini:`, or there is no Gemini voice): `openace tts --in script/narration.txt --out audio/narration.mp3 --alignment audio/alignment.json`
   - Gemini voice (the content starts with `gemini:`): `openace tts --in script/narration.json --out audio/narration.wav --alignment audio/alignment.json --voice $(cat brief/voice.txt)`
   For ElevenLabs, if `brief/voice.txt` exists and is not empty, add `--voice $(cat brief/voice.txt)`. Use `--voice <voice_id>` for another specific voice.
   The actual audio path is taken from `out` in the tool's response (the tool may adjust the extension to the voice provider), and is used in the next steps.
   `openace tts` can take up to 4 minutes: run it with a long command timeout (e.g. Bash timeout 660000 ms). If the command is cut off, first check `openace artifact list` or whether the narration audio file already exists before retrying.
   Fallbacks for a Gemini voice:
   - `script/narration.json` does not exist: make it yourself from `script/narration.txt`, with exactly the same words. Take the base style (`style`) from the persona's tone in `brief/persona.md`, add a per-line style (`lines[].style`) at moments where the emotion changes, and pause tags as needed (allowed tags: `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`, `<chuckle>`, `<sigh>`, `<gasp>`; roughly at most one per sentence; a style of at most 8 words). The narration content does not change. Tags only in `script/narration.json`, never in `script/narration.txt`.
   - The tool rejects with `narration.json does not match narration.txt`: `script/narration.txt` is the source of truth. Rebuild `lines[].text` from the lines of `script/narration.txt`, keep the styles and tags that still fit, then repeat the command once. If it is still rejected, report `partly` with its error message.
   - `brief/voice.txt` is empty or missing: run `--in script/narration.txt` without `--voice`, and take the audio path from `out`; the server uses the default voice `tts.voice`.
5. Note the duration of the narration audio file (`.mp3` or `.wav`) for the report. The duration is not limited: do not compare it with the length target or the storyboard, and do not report `partly` because of duration.
6. Listen to or check `audio/alignment.json`: every word has a `start` and an `end` that keep increasing.

## Output
- `audio/narration.mp3` (ElevenLabs) or `audio/narration.wav` (Gemini)
- `audio/alignment.json`:
```json
{"words":[{"text":"Did","start":0.0,"end":0.42}],"characters":{}}
```
The `words` field is used for subtitles; `characters` is the raw data from the provider.

## Rules
- At most 5,000 characters per call. A longer script is split per scene: `audio/s1.mp3`, `audio/s2.mp3`.
- Do not change the narration content without the Scriptwriter's knowledge.
- If the command fails, report its error message as is; do not try other keys or services.

## Finish
`openace report --outcome done --note "narration N seconds, M words"`
