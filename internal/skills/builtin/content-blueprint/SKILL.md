---
name: content-blueprint
description: "Use when breaking down reference content (a YouTube, TikTok, or Instagram link, or a video the owner uploaded) into a transcript and blueprint: intent, hook, structure, pacing, style, and tone that can be imitated."
---
# Content blueprint

## Steps
1. For each reference link in the brief, run `openace fetch <url>`. The result goes into `source/<platform>-<id>/`; the first line of the output is that folder, then `transcript: captions|auto-captions|stt|none`.
2. For each video the owner uploaded (`source/lokal-*/video.*`), run `openace transcribe <video path>`. The transcript is written in that video's folder. An owner's upload belongs to the owner, so it does not need to be marked "from outside".
3. Read `meta.json` (title, creator, duration, tags, hashtags, fetch date) and `transcript.json` (`segments` with `start`, `end`, `text` in seconds) in each folder.
4. Decide the intent of the content: entertain, teach, or sell. One sentence.
5. Break down the hook: what appears in the first 3 seconds, its on-screen text, and why people keep watching.
6. Map the structure (hook, body, peak, closing or call to action) with the duration of each part, then measure the pacing: words per second, average scene length, number of cuts.
7. Note the visual style (colors, typography, kind of imagery) and the speaking tone (casual, serious, funny).

## Required output
`source/transcript.md`: the title, creator, and URL on top, then one segment per line in the format `[m:ss] text`. For several sources, give one section per source.
```
# <title> | <creator> | <url>
[0:00] text of the first segment
[0:02] text of the second segment
```

`source/blueprint.md`:
```
# Blueprint: <source title>
Source: <url> | Duration: <seconds> | Platform: <name>
## Origin
URL: <url> | Creator: <name> | Fetched: <date from fetchedAt>
## Intent
## Hook (0-3 seconds)
## Structure
| Part | Start-end | Content |
## Pacing
## Visual style
## Tone
## What can be reused
## What must be made new
```

## Rules
- Write findings, not opinions. Include the time (seconds) as evidence.
- The original script and assets may be copied as is when useful. Mark every part taken from outside with `Taken from outside: <url>`.
- If `fetch` fails because yt-dlp is not installed, report blocked with a message asking the owner to install it on the Video tools page.
- If the video is longer than 20 minutes, take only the meta and subtitles: `openace fetch <url> --meta --transcript`.
- `fetch` can take up to 15 minutes and `transcribe` up to 7 minutes. Use a long command timeout.

## Finish
`openace artifact put source/transcript.md`
`openace artifact put source/blueprint.md`
`openace report --outcome done --note "blueprint done"`
