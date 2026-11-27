---
name: script-short-explainer
description: "Use when writing a script for a short vertical explainer-style video of 30 to 60 seconds from research material."
---
# Short explainer script

## Steps
1. Read `research/research.md` and the brief. Pick only one main idea.
2. Write a 1-sentence hook (max 12 words) that is a question, a surprising number, or a bold claim. It must be strong within the first 3 seconds.
3. Build 3 to 5 body points. Each point: one fact, one simple explanation, one picture.
4. Close with one sentence of conclusion and a call to action (save, follow, comment).
5. Calculate the duration: 2.5 to 3 words per second. Target a total of 30 to 60 seconds, at most 90 seconds.
6. Split it into scenes of 3 to 8 seconds. The details of the split are in the `storyboard-format` skill.

## Output
- `script/script.md`:
```
# <title>
Estimated duration: <seconds> seconds | Word count: <n>
## Hook
## Body
## Closing
```
- `script/storyboard.json` (see `storyboard-format`).

## Style
- Short sentences, spoken language, no term left unexplained.
- One scene, one idea. Avoid long paragraphs.
- On-screen text reinforces the narration, it does not copy it word for word.
- The narration text must be readable by a TTS engine: write numbers and abbreviations as they are spoken.

## Finish
`openace artifact put script/script.md`
`openace artifact put script/storyboard.json`
`openace report --outcome done --note "script N seconds, M scenes"`
