---
name: motion-animation
description: "Use when making a motion graphics video with Remotion from a timestamped storyboard: filling motion.json, writing the scene components, and rendering the Motion composition."
---
# Motion graphics animation

## Steps
1. Read `brief/visual.md` and take the fps from the "# Frame rate (fixed)" section (e.g. "24 fps"). Without that section, use 30. fps must be an integer from 24 to 60.
2. Colors: use the colors in the `## Colors` section of `brief/persona.md`; if empty, use the palette from `brief/visual.md`.
   Order `theme.colors` with the persona's main accent first: `colors[0]` is the accent color (the active subtitle word and highlights), `colors[1]` is the background of the "Sources" card and of example scenes (fallback `#101820`).
   Do not use `colors[0]` as the full background of a scene behind the subtitle area: the active subtitle word uses that color and becomes unreadable.
3. Fonts: use the names `- Heading:` and `- Body:` in the `## Font` section of `brief/persona.md` (heading and body); if empty, follow the font in the visual style; if neither names a font, use `sans-serif`.
4. Write `remotion/src/data/motion.json` from `script/storyboard.json`, `audio/alignment.json`, and `script/sources.json`:
   `{"fps":30,"audio":"audio/narration.mp3","alignment":"audio/alignment.json","scenes":[{"id":"s1","start":0,"end":3.2}],"captions":{"enabled":true,"combineMs":800},"theme":{"colors":["#112233"],"headingFont":"Poppins","bodyFont":"Inter"},"logo":"brief/logo.png","sources":[{"title":"…","site":"…"}],"sourcesTitle":"Sources","endCardSeconds":3.5}`
   The `audio` value is the narration audio file that exists in `audio/` (`audio/narration.mp3` or `audio/narration.wav`); check which one exists first, the example above uses `audio/narration.mp3`.
   `captions` (`{"enabled":true,"combineMs":800}`) and `endCardSeconds` (3.5) are fixed values: copy them as is. `sources` here is only `title` and `site` (no `url`). Scenes must be contiguous from 0 (`start` equals the previous `end`). `logo` only when `brief/logo.*` exists. `sources` has at most 5; without sources, there is no closing card.
   When the video has sources, set `sourcesTitle` (the title of the closing sources card, default `Sources`) in the content language, e.g. "Sources" in English; leave it out when there are no sources.
5. Write one component per scene in `remotion/src/scenes/` and register it in `src/scenes/index.ts` with the scene's `id` as the key. Fill the scene from that scene's `onScreenText` and `visual` in the storyboard. A component receives `{durationInFrames, theme}`. Do not edit `Root.tsx`.
   Optional: background images or textures may be made with `openace image` (save them in `design/`, reference them with `staticFile("design/<name>.png")`).
6. Work on one scene at a time, then check: `openace render frames --composition Motion --at <seconds>`. Fix before moving on.
7. Full render: `openace render video --composition Motion`, then check the result with `openace render frames --in renders/video.mp4 --count 6`.
8. Report any font that fell back to `sans-serif` (not loaded) in the final note.

## Output
- `remotion/src/data/motion.json`, `remotion/src/scenes/*.tsx`, `src/scenes/index.ts`
- `renders/video.mp4`

## Rules
- The word-by-word subtitles and the "Sources" card are drawn by the composition itself from the alignment and `sources`; do not write them in the scene components.
- Do not edit `Root.tsx` or composition files outside `src/scenes/` and `motion.json`.
- A render can take several minutes: use a long timeout (Bash timeout 1020000 ms). If an error says Remotion is not set up, report blocked.

## Finish
`openace report --outcome done --note "N scenes, D seconds, fps F"`
