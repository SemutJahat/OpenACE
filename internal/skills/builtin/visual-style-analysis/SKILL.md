---
name: visual-style-analysis
description: "Use when breaking down the look of one or more reference videos (links or owner uploads) shot by shot into a reusable visual style with a Shot pattern, then saving it to Master Data."
---
# Visual style analysis

Study all the videos together, then save one style. At least one new video is needed.

## Steps
1. **Fetch the videos.** For each link, run `openace fetch <url> --video --transcript` (the transcript helps to read the text style and captions). The first line of the `fetch` output is the source folder. For each uploaded video, use its file directly (`source/lokal-*/video.*`); its source folder is `source/lokal-*`, the folder that holds `meta.json`.
2. **Check each video.** Run `openace visual check <source folder>`. If the result is not `new`, note `skipped: already analyzed` and do not use it. If no `new` video remains, do not save anything: write the report straight away (step 10) with one line per video and one line `not saved: no new video`.
3. **Take frames.** Run `openace frames <video> [--count N]`. Frames are written to `analysis/frames/<folder>/` (at most 24 per video).
4. **Break it down shot by shot.** Run `openace shots <video>` on each video and follow the reference-breakdown skill: write `analysis/breakdown.md` and the `## Shot pattern` section. With several videos, the pattern describes what the group shares and names its most typical video.
5. **Study the look.** Look at the frames and captions of all the videos, then find what is consistent: colors, on-screen text, composition, camera movement, editing tempo, texture. All the videos must share one look. To group them, first classify each video following step 7 (family and art style per video). If they do not all match, save only the largest group that has the same look (same family and art style); if two groups are the same size, pick one and note the other as not saved; a group of one video is fine. Videos left out are noted `not saved: look differs from the other videos`. One job saves at most ONE style: never call `visual save` more than once.
6. **Write the style** in `analysis/style.md`, only from the videos of the group that will be saved (not the videos left out), with these sections, in order:
   - Summary
   - Color palette (hex)
   - Typography and on-screen text
   - Composition and framing
   - Camera movement and transitions
   - Editing tempo
   - Shot pattern (from step 4, as the reference-breakdown skill formats it; its heading line is exactly `## Shot pattern`, which is how OpenACE knows the style has one)
   - Grading and texture
   - Recurring elements
   - Do and don't
   - Base image prompt
7. **Classify.** Pick one family and one art style from this built-in list, exactly as written:
   - 2D & Anime: Cel-shaded 2D, 90s anime, Classical hand-drawn, Rotoscoping, Comic book, Kinetic typography
   - 3D & CGI: Pixar-style 3D, Low-poly 3D, Isometric 3D, Raytraced CGI, Miniature diorama
   - Tactile & Stop-Motion: Claymation, Paper cutout, Paper stop-motion, Wooden figurine, Sand, Mixed media
   - Painterly & Graphic: Watercolor, Gouache storybook, Ink wash, Woodcut, Risograph, Neon punk, Graphic noir, Pixel art
   - Motion Graphics: Frame-by-Frame, Isometric 2.5D, Flat Vector, Line Art, 3D Render, Shape Morph, Sticker Explainer, Cyberpunk HUD, Collage, Aurora & Glassmorphism, Geometric Bauhaus, 80s Synthwave, Pixel Art, Liquid Motion, Variety Captions
   - Live Action & Lainnya (the family name is fixed, keep it as written; it means "Live Action & Others"): free text (e.g. "Live action vlog", "Screen recording")

   For explainer animation, motion design, UI or infographics, and kinetic animation, prefer the `Motion Graphics` family; if the look matches one of the built-in Motion Graphics names, use exactly that name.

   Free text may only be used under `Live Action & Lainnya`. Write `analysis/signature.json` containing `palette` (a list of `#RRGGBB` hex, 1 to 12), `typography`, `pacing` (`slow`, `medium`, or `fast`), and `camera`.
8. **Compare with the collection.** Run `openace visual list --signatures`; styles with a Shot pattern show `"pattern": true`. Same means same family and same art style (ignore differences in letter case and spaces). A close match in another family also counts as the same (e.g. `Pixel art` with `Pixel Art`, `Isometric 3D` with `Isometric 2.5D`).
9. **Skip or save.** When `analysis/style.md` has a `## Shot pattern` section, always save, even when the look matches an existing style: a style with a Shot pattern may share its family and art style. Name it `<art style> – <rhythm or format> (<short source title>)` unless the brief names the style. Skip as same only when `openace shots` failed for every video and there is no Shot pattern.
   - If same: `openace visual skip --source a,b --same-as <id>` (source folders separated by commas). `--source` holds only the videos of that group; videos left out are not included and are noted `not saved: look differs from the other videos`. The style text and frames come only from the videos of that group.
   - If different: pick at most 12 frames (jpg, from `analysis/frames/` or `analysis/shots/`) that cover the main shot types of the pattern, then run `openace visual save --name "<style name>" --summary "<one-sentence summary>" --family "<family>" --art-style "<art style>" --signature analysis/signature.json --style analysis/style.md --sources a,b --frames f1,f2`. `--sources` holds only the videos of that group (at least 1).
   - Without a Shot pattern, name it after the look (e.g. "Warm pastel claymation"). If the brief names a style, use that name.
10. **Write the report.** `analysis/report.md` holds one line per video: `saved: <name>`, `skipped: already analyzed`, `skipped: same as <name>`, `not saved: look differs from the other videos`, `not saved: no new video`, or `failed: <reason>`.

## Rules
- Write findings with evidence (frame number or second), not opinion.
- A video that fails to fetch must not stop the others: note `failed: <reason>` and continue.
- If `fetch` fails because yt-dlp is not installed, report blocked with a message asking the owner to install it on the Video tools page.
- `fetch` can take up to 15 minutes and `transcribe` up to 7 minutes. Use a long command timeout.

## Finish
`openace artifact put analysis/report.md`
`openace report --outcome done --note "visual analysis done"`
