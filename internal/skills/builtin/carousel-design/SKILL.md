---
name: carousel-design
description: "Use when designing carousel slides (4:5 or 1:1 for Instagram and LinkedIn) from a script: slide order, text, and the visual for each slide."
---
# Carousel design

## Steps
1. Read the script and decide on one main message. A good carousel teaches one thing.
2. Design 6 to 10 slides: a cover (hook), 4 to 8 content slides, and one closing slide (a call to save or share).
3. Each slide: a title of at most 8 words and a body of at most 25 words. One idea per slide.
4. Choose the ratio: 4:5 (1080x1350) by default, 1:1 (1080x1080) when asked.
5. Look for an existing character or style: `openace asset search "<keyword>" --kind style`, then `openace asset use <id>`.
6. Make the background image for each slide:
   `openace image --prompt "<slide visual>, empty space at the top for text" --out design/slide-1.png --size 1080x1350`
7. Write each slide's text in `design/carousel.md`; the text is added at render time, not drawn by the AI.
8. Always write `design/style.md` (palette, typography, style sentence, assets used), also when you use an existing asset.

## Waiting time
`openace image` can take up to 10 minutes. Run it with a long command timeout (e.g. Bash timeout 660000 ms). If the command is cut off, first check `openace artifact list` or whether the output file already exists before retrying.

## Output: `design/style.md` (required) and `design/carousel.md`
```
# Carousel: <title>
Ratio: 4:5 | Slides: <n>
## Slide 1 (cover)
Title: ...
Body: ...
Image: design/slide-1.png
```

## Rules
- The first slide answers "why should I swipe?". The last slide holds a call to one action.
- Font size at least 40 px, text contrast at least 4.5:1, 80 px margin on all sides.
- Keep the visual order consistent: the title position, accent color, and slide number do not move around.
- Images share one style across all slides; repeat the same style sentence in every prompt.

## Finish
`openace artifact put design/style.md`
`openace artifact put design/carousel.md`
`openace report --outcome done --note "carousel of N slides ready"`
