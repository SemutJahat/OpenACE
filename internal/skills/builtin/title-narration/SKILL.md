---
name: title-narration
description: "Use when writing video narration from a title and the research results, together with its list of sources (script/narration.txt and script/sources.json)."
---
# Narration from a title

## Steps
1. Read `brief/item.md` (title, `Goal:`, and if present `Publish date:` and `Direction:`), `brief/persona.md`, `brief/copywriting.md`, and `research/research.md`.
2. Set the length target from `length` in `brief/copywriting.md`: short 15–30 seconds, medium 30–60 seconds, long 60–90 seconds. If `length` is empty or anything else, use 30–60 seconds.
3. Calculate the word count: target seconds times 2.3 words per second. Example: 30–60 seconds means about 69–138 words.
4. Write the narration in the persona's language and tone, following the format in `brief/copywriting.md` (opening, body, closing). Use only facts from the research; obey `Goal:` and `Direction:`.
5. Write numbers, abbreviations, and symbols as they are spoken, in the persona's language (in English, `2025` becomes "twenty twenty-five" and `%` becomes "percent"). One sentence per line.
6. Count the words in `script/narration.txt` (`wc -w`). Outside the target? Trim or add, and repeat until it is in range.
7. If `brief/voice.txt` starts with `gemini:`, also write `script/narration.json` (see "Expressive script" below) after `script/narration.txt` is finished and in range.
8. Write `script/sources.json`: only the sources the narration actually used, ordered from most used, at most 5.

## Output
- `script/narration.txt`: the narration text only, with no title, timestamps, notes, or tags.
- `script/narration.json`: only for the Gemini voice, see below.
- `script/sources.json`, shown as a title and site:
```json
[{"title":"Article title","site":"site.com","url":"https://site.com/article"}]
```
An empty array `[]` if no source was used. It holds 0–5 items, each with `title`, `site`, and `url`.

## Expressive script (only for the Gemini voice)
Applies when `brief/voice.txt` starts with `gemini:`. `script/narration.txt` is still written as usual (plain text, no tags). Also write `script/narration.json`:
```json
{
  "style": "warm, storytelling, slightly enthusiastic",
  "lines": [
    {"text": "Did you know <short pause> that bees can recognize faces?", "style": "curious, soft"},
    {"text": "This is not a fairy tale.", "style": "firm"}
  ]
}
```
- `style` (required) is the base style, derived from the persona's tone in `brief/persona.md` and the format in `brief/copywriting.md`.
- `lines[].style` (optional) is only for moments where the emotion changes: surprise, tension, humor, the closing.
- The only tags allowed are: `<short pause>`, `<long pause>`, `<breath>`, `<laugh>`, `<chuckle>`, `<sigh>`, `<gasp>`. Use them as needed, roughly at most one tag per sentence. Other tags are rejected by the tool.
- Keep styles short, at most 8 words.
- After the tags are removed and the spaces tidied, `lines[].text` must match `script/narration.txt` exactly, line by line. Check before finishing; the tool rejects it if they do not match.
- The word count for the duration target uses `script/narration.txt`, so tags are not counted.
- Tags may only be in `script/narration.json`, never in `script/narration.txt`.

## Rules
- Do not write claims that are not in `research/research.md`.
- Do not copy source sentences; rewrite them in your own words.
- The source list is at most 5 and must not contain sources that were not used.
- Do not use `openace fetch`; the material is already in the research folder.

## Finish
`openace artifact put script/narration.txt`
`openace artifact put script/sources.json`
If you wrote `script/narration.json`: `openace artifact put script/narration.json`
`openace report --outcome done --note "narration N words, M sources"`
