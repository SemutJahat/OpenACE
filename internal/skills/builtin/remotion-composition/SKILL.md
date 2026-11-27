---
name: remotion-composition
description: "Use when assembling a video or carousel with Remotion in the remotion/ folder: filling video.json or carousel.json, changing the composition if needed, then rendering through openace render."
---
# Remotion composition

## Structure of remotion/
```
remotion/src/index.ts                  calls registerRoot(RemotionRoot)
remotion/src/Root.tsx                  RemotionRoot: registers the Main, Slide, SlideSquare compositions
remotion/src/types.ts                  data types of video.json and carousel.json
remotion/src/timing.ts                 computes frames from seconds and fps
remotion/src/Main.tsx                  9:16 video from data/video.json
remotion/src/Slide.tsx                 carousel slide from data/carousel.json
remotion/src/components/Scene.tsx      one scene: image, motion, on-screen text
remotion/src/components/Captions.tsx   subtitles from the alignment
remotion/src/data/video.json
remotion/src/data/carousel.json
remotion/public/                       copy of the production's media (filled by the server, do not edit)
```
Compositions: `Main` 1080×1920 @30fps; `Slide` 1080×1350 and `SlideSquare` 1080×1080, one frame, and `index` chooses the slide (default 0). An out-of-range index fails with the message "slide N does not exist; slide count is M".

## remotion/src/data/video.json
```json
{"audio":"audio/narration.mp3","alignment":"audio/alignment.json","transitionSeconds":0.4,
 "captions":{"enabled":true,"combineMs":1200},
 "scenes":[{"image":"design/a.png","seconds":4.5,"motion":"zoom-in","text":"optional on-screen text"}]}
```
- `audio` is the narration audio file that exists (`audio/narration.mp3` or `audio/narration.wav`); check which one exists first. `audio` and `alignment` may be `null` (a video without narration or subtitles).
- `motion`: `zoom-in`, `zoom-out`, `pan-left`, `pan-right`, or `none`. `text` may be removed.
- Video duration = the sum of `seconds` of all scenes, at least 1 second.

## remotion/src/data/carousel.json
```json
{"background":"#111111","foreground":"#ffffff","accent":"#ffcc00","font":"Poppins, sans-serif",
 "slides":[{"image":"design/slide-1.png","title":"…","body":"…"}]}
```
- `image` may be `null` for a text-only slide. Colors and font come from `design/style.md`.
- `layout` (optional, per slide): `background` (default) places the image full-frame in one frame and puts the title and body over it, at the top inside an 80 px margin, with a gradient in the `background` color so the text is readable. This fits Designer images that leave empty space at the top. `card` shows the image as a rounded card with the text below it.

## Filling the data
1. Read `script/storyboard.json` and `design/style.md`. The Designer makes one image per scene, `design/s1.png`, `design/s2.png`, and so on in storyboard order. If the names differ, pick the image in `design/` that best matches that scene's visual; the scene order follows the storyboard. If there is no scene image at all, report blocked (the Composer cannot make images).
2. Compute `seconds` from `audio/alignment.json`. Map words to scenes by counting the words of each storyboard scene's `narration` in order. Scene i runs from the `start` of its first word to the `start` of the first word of the next scene; the first scene starts at 0; the last scene ends at the `end` of the last word plus a tail of about 0.5 seconds. That way the sum of `seconds` automatically equals the audio length.
3. Media paths are always relative to the production root (`design/a.png`, `audio/narration.mp3` or `audio/narration.wav`), not `public/...` and not absolute paths.

## When to change the React code
Order, duration, motion, text, and colors are handled through data alone. Change `Main.tsx`, `Slide.tsx`, or `components/` only when the brief or the style guide needs a layout, effect, or animation that cannot be reached through data.
In code, media must be referenced with `staticFile("<path from the production root>")`, e.g. `staticFile("design/a.png")`: the server copies the media into `public/` with the same structure. Do not use internet URLs, absolute paths, or install new packages.

## 9:16 safe zone
Subtitles and on-screen text must sit between 250 px from the top and 420 px from the bottom, with an 80 px left and right margin. The area outside is covered by app buttons and text.

## Video or carousel
If the required Output contains slides/*.png, follow the carousel steps only (do not render a video). Otherwise, follow the video steps.

## Video steps
1. Fill `remotion/src/data/video.json`.
2. Quick check: `openace render frames --composition Main --count 6` (result `renders/contact.png`). Use `--at 1,5.5,10` for specific seconds.
3. Inspect the contact sheet: each scene's image is right, the text is inside the safe zone, no empty frames. Fix, then repeat step 2.
4. Full render: `openace render video` (default `--composition Main --out renders/video.mp4`).
5. Check the result: `openace render frames --in renders/video.mp4 --count 6`, then inspect its contact sheet again.
6. Report: `openace report --outcome done --note "video N seconds, M scenes"`.

## Carousel steps
1. Read `design/carousel.md` from the Designer (the carousel-design skill). Each `## Slide N` section becomes one `slides[]` entry in the same order: `Title:` → `title`, `Body:` → `body`, `Image:` → `image` (the path as is, e.g. `design/slide-1.png`; `null` if there is none). Use the Designer's text as is, do not rewrite it.
2. Read the `Ratio:` line. `4:5` (or missing) means the `Slide` composition (1080×1350), `1:1` means `SlideSquare` (1080×1080).
3. Take `background`, `foreground`, `accent`, and `font` from the palette and typography in `design/style.md`. Choose a `foreground` that contrasts with `background`.
4. The Designer's image is a full background with empty space at the top for text, so keep the default `layout` (`background`). Use `"layout":"card"` only when the image is a small illustration that does not work as a background.
5. Fill `remotion/src/data/carousel.json`.
6. Render each slide, with `index` starting at 0 and file names starting at 01:
   `openace render still --composition Slide --props '{"index":0}' --out slides/01.png`
   then `{"index":1}` to `slides/02.png`, and so on. Use `--composition SlideSquare` for the 1:1 ratio.
7. Open each PNG, make sure the text is not cut off and is readable over the image, then report with the number of slides.

## Time and retries
- A render can take several minutes, plus queue time. Run render commands with a long timeout (Bash timeout 1020000 ms).
- If the command is cut off, first check `openace artifact list` or whether the output file already exists before retrying.
- Only one render runs at a time on the server; later commands wait their turn.
- Rendered files are registered automatically as artifacts.
- If a render fails, read the error message, fix the data or code, then retry. If the error says Remotion is not set up, report blocked. If the error says the Remotion setup is in progress, wait a few minutes then retry.
