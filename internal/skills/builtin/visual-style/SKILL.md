---
name: visual-style
description: "Use when defining the visual style guide (palette, typography, mood) and making consistent background or scene images for one production."
---
# Visual style

## Steps
1. You must first search for an existing style or location:
   `openace asset search "<keyword>" --kind style`
   `openace asset search "<keyword>" --kind location`
2. If one fits, use it: `openace asset use <id>` and then pass the files in the `dir` folder from its output as `--ref`.
3. Always write `design/style.md` (format below) before making images, also when using an existing asset: note the asset used and its reference files.
4. Make each scene's image from the `visual` field in `script/storyboard.json`:
   `openace image --prompt "<scene visual>. Style: <style summary>" --out design/s1.png --ref design/char-main.png --size 1080x1920` (`--ref` only for files that exist)
5. Check all images side by side: palette, lighting, and lines must feel like one family.
6. Save the styles and locations worth reusing:
   `openace asset save --kind style --name "<style name>" --tags <tag1>,<tag2> design/s1.png`

## Waiting time
`openace image` can take up to 10 minutes. Run it with a long command timeout (e.g. Bash timeout 660000 ms). If the command is cut off, first check `openace artifact list` or whether the output file exists before repeating.

## Required output: `design/style.md`
```
# Visual style
## Mood (3 words)
## Palette (hex codes: background, primary, accent, text)
## Typography (title, body, minimum size 48 px)
## Characters (fixed description + reference file)
## Base prompt (the style sentence repeated in every image)
## Prohibitions
```

## Rules
- 9:16 format (1080x1920). Keep the safe area: 150 px at the top and 250 px at the bottom free of important text.
- Text contrast against the background at least 4.5:1.
- One image per scene, named `design/<scene id>.png`.
- Do not put text inside AI images; on-screen text is added at render time.

## Finish
`openace artifact put design/style.md`
`openace report --outcome done --note "style and N scene images ready"`
