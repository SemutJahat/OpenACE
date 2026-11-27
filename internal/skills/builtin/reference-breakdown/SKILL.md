---
name: reference-breakdown
description: "Use when breaking a reference video down shot by shot: how each shot was made, with evidence, and the Shot pattern a new video on another topic can follow."
---
# Reference breakdown

Method and taxonomy adapted from rea-video by JuneYaooo (https://github.com/JuneYaooo/rea-video), Apache-2.0.

You are reverse-engineering how a video was made, so a new video on another topic can reuse its frame: rhythm, shot types, transitions and look. Never its content.

## Steps
1. **Cut it.** Run `openace shots <video>`. It prints the folder `analysis/shots/<folder>/`, the shot count and the overview sheets. `shots.json` has each shot's `start`, `end`, `duration` and three frames (`NNN_a.jpg` first, `NNN_b.jpg` middle, `NNN_c.jpg` last). If cuts look wrong (a fade split in many shots, or obvious cuts missed), run it again with `--threshold 0.4` (fewer cuts) or `--threshold 0.2` (more cuts).
2. **Look first.** Read `overview.jpg` (numbered cells, one per shot) for the whole video, then each shot's three frames. Use the `fetch` transcript for narration and captions.
3. **Production method per shot**, exactly one of: `live action`, `film/TV clip`, `AI video`, `avatar` (a talking portrait driven by audio), `3D render`, `2D animation`, `stop-motion`, `code/template` (motion graphics, kinetic text, UI, charts, slide cards), `screen recording`, `still with motion` (pan or zoom on a photo), `static frame`. For live action, also note AI edits: face swap, lip-sync, restyle, outfit or background swap.
4. **Evidence before verdict.** Every label cites what is visible, with the shot number and second:
   - AI video: warping hands or fingers, text that melts or is not real letters, objects that merge, physics that drifts, identity that shifts between frames.
   - code/template: edges and geometry that stay exact, perfectly even easing, text that is part of the picture.
   - still with motion: the whole frame moves as one flat plane, nothing inside it moves.
   - 3D render vs AI video: stable geometry and shadows across frames point to 3D; flicker and morphing point to AI.
   - Not sure means `uncertain (leaning X)`, never a guess stated as fact. Style alone is not evidence (cartoon 3D can be AI or a Blender render). Missing metadata is not evidence (platforms strip it).
5. **Per shot also:** shot size and camera move; the transition into the next shot (cut, crossfade, whip, zoom-through, match cut, wipe); narrative role (`hook`, `context`, `information`, `proof`, `turn`, `conclusion`, `call to action`, `mood`); on-screen text and how it enters; stickers, emoji or picture-in-picture; which shots show the same set or subject.
6. **Whole video:** what the first 1–3 seconds do to hold attention; the shot rhythm (average and range of shot length, cuts per 10 seconds, whether cuts follow the beat, the words or neither); the order of narrative roles; the mix of production methods.
7. **Rebuild route in OpenACE** for each shot:
   - `code`: code/template, kinetic text, UI, charts. Animated in code in Remotion.
   - `image`: AI video, 3D render, 2D animation, stop-motion, live action, film/TV clip, avatar, still with motion, static frame. A key frame made with `openace image` in the style's look, animated in the scene (pan, zoom, parallax, layered elements).
   - `asset`: screen recording and other real material. The production's own asset when it has one, otherwise a code mock-up. Never the reference's pixels.
8. **Write `analysis/breakdown.md`:** one row per shot with number, seconds, method and its evidence, shot size and camera, transition, narrative role, on-screen text, route. Then the whole-video findings.
9. **Write the `## Shot pattern` section** of `analysis/style.md` (the format below).

## `## Shot pattern` format
- **How to use** (one paragraph): one scene per row; scale every row's seconds by one factor to fit the new narration; keep the hook; follow the narrative roles and routes; use the new topic's subject, never the reference's.
- **Rhythm:** average shot length, range, cuts per 10 seconds, what cuts follow.
- **Hook:** what the first 1–3 seconds do.
- **Sequence** table, one row per shot (at most 120):

| # | seconds | share of video | narrative role | method | rebuild route | shot size / camera | transition | visual pattern |
|---|---|---|---|---|---|---|---|---|

  `visual pattern` describes the shot in general terms ("hands hold the product up to the camera"); a row showing the same set or subject as an earlier one adds `same set as N`, so its key frame can be reused.
- **Image prompts:** one prompt fragment per kind of `image` row (subject placeholder, framing, light, texture, palette).

## Rules
- Never name the reference's product, person, brand, logo or script in the Shot pattern; describe roles ("the presenter", "the product").
- Keep what you saw apart from what you infer; mark inferences.
- Do not copy the reference's footage, frames, music or voice into anything a production uses.
