---
name: copywriting-format
description: "Use when breaking down the script of a reference video (a link or an owner's upload) into a reusable copywriting format, then saving it to Master Data without duplicates."
---
# Copywriting format

Work one video at a time, then write the report at the end.

## Steps
1. **Get the transcript.** Read `brief.md` and the list of sources. For each link, run `openace fetch <url> --meta --transcript`. The first line of the `fetch` output is the source folder. For each uploaded video, run `openace transcribe <video path>` with the file `source/lokal-*/video.*`; the source folder is `source/lokal-*`, the folder that holds `meta.json`.
2. **Skip videos that are already known.** Run `openace copywriting check <source folder>`. If the result is not `new`, note `skipped: already analyzed` and move on to the next video.
3. **Write the format** in `analysis/<folder>/format.md` with these sections, in order:
   - Summary
   - Hook (first 3 seconds)
   - Structure per part with timing
   - Sentence patterns and language style
   - Emotion/trigger
   - CTA
   - Length and pacing
   - Fill-in template
   - Short example
4. **Write the signature and transcript.**
   - `analysis/<folder>/signature.json` holds five keys: `hookType`, `structure` (an ordered list of part names), `ctaPattern`, `persuasion`, `length` (`short`, `medium`, or `long`).
   - `analysis/<folder>/transcript.md` holds one segment per line: `[m:ss] text`.
5. **Compare with the collection.** Run `openace copywriting list --signatures`. The same means the same hook type, the same order of parts (beats), and the same CTA pattern (ignore case and spacing differences).
6. **Skip or save.**
   - If the same: `openace copywriting skip --source <folder> --same-as <id>`.
   - If different: `openace copywriting save --source <folder> --name "<pattern name>" --language <code> --signature analysis/<folder>/signature.json --format analysis/<folder>/format.md --transcript analysis/<folder>/transcript.md`.
   - Name it after the pattern (e.g. "Question hook, 3 points, comment CTA"), not after the topic.
7. **Write the report.** `analysis/report.md` holds one line per video: `saved: <name>`, `skipped: already analyzed`, `skipped: same as <name>`, or `failed: <reason>`.

## Rules
- Write findings with time evidence (seconds), not opinions.
- A video that fails to fetch must not stop the others: note `failed: <reason>` and continue.
- If `fetch` fails because yt-dlp is not installed, report blocked with a message asking the owner to install it on the Video tools page.
- `fetch` can take up to 15 minutes and `transcribe` up to 7 minutes. Use a long command timeout.

## Finish
`openace artifact put analysis/report.md`
`openace report --outcome done --note "copywriting analysis done"`
