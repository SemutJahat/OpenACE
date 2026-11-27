---
name: script-short-story
description: "Use when writing a script for a short vertical story-style video (narration with a character, conflict, and an ending) of 30 to 90 seconds."
---
# Short story script

## Steps
1. Define the main character, their desire, and their obstacle in three sentences.
2. Start in the middle of the action or at the oddest moment (the hook). Do not start with a long introduction.
3. Use this structure: hook, situation, rising conflict, turning point, ending. Give each part a duration.
4. Give one concrete detail per scene (an object, a sound, a color) so it is easy to visualize.
5. End with a surprise, a message, or a question that makes the viewer watch again.
6. Calculate the duration: 2.5 to 3 words per second. Target 30 to 90 seconds.

## Output
- `script/script.md`:
```
# <title>
Estimated duration: <seconds> seconds
## Characters
- <name>: <short trait, for the Designer to use>
## Story
<narration per scene>
```
- `script/storyboard.json` (see `storyboard-format`). In the `visual` field, write the character name exactly as in the Characters section so the Designer uses the same character.

## Style
- Consistent point of view (first or third person), do not mix.
- Short dialogue, at most two lines in a row.
- Do not explain feelings; show them through actions.
- Write numbers and abbreviations as they are spoken so the TTS does not get them wrong.

## Finish
`openace artifact put script/script.md`
`openace artifact put script/storyboard.json`
`openace report --outcome done --note "story N seconds, M scenes"`
