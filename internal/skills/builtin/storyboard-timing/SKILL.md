---
name: storyboard-timing
description: "Use when splitting voiced narration into scenes with start and end times taken from audio/alignment.json."
---
# Storyboard from timestamps

For timing and fields, this skill replaces `storyboard-format`: scenes of 2–6 seconds with times from the alignment (not 3–8 seconds from the word count), and `start` and `end` are added even though `storyboard-format` only names its own fields.

## Steps
1. Read `script/narration.txt`, `audio/alignment.json` (words with `start` and `end` in seconds), and `brief/visual.md`.
2. Split the narration into scenes of about 2–6 seconds, at sentence boundaries or pauses. One scene, one idea.
3. Match the scene's words to `audio/alignment.json` in order from the start; no word may be skipped or counted twice.
4. A scene's `start` is the `start` of its first word. A scene's `end` is the `start` of the next scene's first word, so scenes connect without gaps.
5. The first scene starts at 0. The last scene ends at the `end` of the last word plus 0.5 seconds.
6. Fill `onScreenText` (short on-screen text, max 8 words, may be empty `""`) and `visual` (what appears and moves, using the style terms in `brief/visual.md`).
7. Fill `narration` with the scene's sentences exactly as in the narration, and `durationSec` with `end` minus `start`.

## Output: `script/storyboard.json`
The `storyboard-format` fields (`id`, `durationSec`, `narration`, `onScreenText`, `visual`) are still used, plus `start` and `end`:
```json
{"scenes":[{"id":"s1","start":0,"end":3.2,"durationSec":3.2,"narration":"Did you know honey never spoils?","onScreenText":"Honey never spoils","visual":"Big text appears, honey drips"}]}
```
The Animator reads `id`, `start`, and `end` for `motion.json`, and `onScreenText` and `visual` for the scene content.

## Rules
- Times always come from `audio/alignment.json`, not from an estimate of the word count.
- `id`s are sequential `s1`, `s2`, and so on; each scene's `start` equals the previous `end`.
- Do not change the narration content; report script problems, do not fix them yourself.

## Finish
`openace artifact put script/storyboard.json`
`openace report --outcome done --note "N scenes, total D seconds"`
