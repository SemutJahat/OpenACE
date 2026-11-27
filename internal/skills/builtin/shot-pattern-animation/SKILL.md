---
name: shot-pattern-animation
description: "Use when brief/visual.md has a \"## Shot pattern\" section: build each storyboard scene by its route (image key frame, code, or asset) and the pattern's transitions."
---
# Animating a Shot pattern

Use only when `brief/visual.md` has a `## Shot pattern` section; otherwise ignore this skill. The Storyboarder has already cut one scene per pattern row; each scene in `script/storyboard.json` has `"pattern"` (the row number) and `"route"` (`"code"`, `"image"` or `"asset"`). Follow the pattern's frame with this production's own topic, never the reference's content.

## Steps
1. `route: "image"`: make the key frame first with `openace image --prompt "<prompt>" --size 1080x1920 --ref brief/visual/<frame>.jpg --out design/<scene id>.png`. The prompt is the row's image prompt fragment from the pattern with this scene's subject; no text inside the image. Animate it in the scene component with `staticFile("design/<scene id>.png")`: pan, zoom, parallax or layers, as the row's camera says.
2. A row marked `same set as N` reuses scene N's key frame with another crop, zoom or layer instead of a new image.
3. `route: "code"`: animate in code, as `motion-animation` describes.
4. `route: "asset"`: use the production's asset in `assets/` when there is one; otherwise a code mock-up. Never the reference's frames.
5. Many scenes: one shared component with props may serve several scene ids in `src/scenes/index.ts`.
6. No image: when `openace image` fails because no image engine is set, or the engine fails twice for a scene, animate that scene in code instead and keep going. List those scenes in the final report note. Never block the production on images.
7. Transitions follow the pattern's column as entry and exit animation inside each scene component (scenes play back to back; do not edit `Root.tsx` or the Motion composition).

## Rules
- The pattern sets rhythm, roles, routes and look; persona colors and fonts still win as `motion-animation` says.
- Never name or show the reference's product, person, brand or script.
- Scenes without `route` are animated in code, as `motion-animation` describes.
