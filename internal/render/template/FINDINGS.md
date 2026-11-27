# Remotion template findings (Plan 4, Task 1)

Date: 2026-11-21. macOS arm64, Node v26.8.2, Remotion 4.0.545.

## Real test results (testdata/)
- `video`: MP4 h264 yuv420p 1080x1920 30 fps + aac 48 kHz stereo (`npx remotion ffprobe`), 159 frames for two scenes of 2.5 s + 2.8 s. Progress events: `bundling` -> `rendering` -> `encoding` -> `done`.
- `still` (`Slide`, index 1): PNG 1080x1350. `stills` (frames 0 and 45, scale 0.25): two PNGs of 270x480.
- Subtitles highlighted word by word; on-screen text and subtitles inside the safe zone (250 px top, 420 px bottom, 80 px sides).

## Timing
- First render (bundling + Chrome Headless Shell download): about 37 seconds.
- Later renders, 5.3 seconds of video: about 11 seconds in total (bundling included; the bundle is rebuilt on every call).

## Chrome Headless Shell
- Location: `<template>/node_modules/.remotion/chrome-headless-shell/mac-arm64/chrome-headless-shell-mac-arm64/` (inside the template's `node_modules`, not in the home folder). It is lost when `node_modules` is deleted.

## `node_modules` symlink (Step 6): WORKS
- A copy of `src/`, `package.json`, `tsconfig.json` and `remotion.config.ts` in another folder (`out/prod/remotion/`), with `node_modules` as a symlink to the template's `node_modules`. `render.mjs` runs from `<template>/scripts/` with **cwd = the template folder**, `entry` points at the copy's `src/index.ts`, and `publicDir` is separate. Result: success, 454 KB MP4, 11.5 seconds, the same Chrome reused (not downloaded again).
- **cwd requirement:** with any other cwd (for example `/`) the render fails: `ENOENT: mkdir '/.remotion'`. Remotion uses the cwd to find the `.remotion` folder and Chrome, so the Go side must run the process with `cmd.Dir = <home>/remotion-template`.
- `render.mjs` must run from the shared template copy (the `@remotion/*` imports resolve relative to the script's location), not from the production copy.

## Notes
- Composition data (`video`, `carousel`) is passed through `inputProps` (`{"video":{...}}`, `{"carousel":{...},"index":n}`); without inputProps, `src/data/*.json` is the default.
- npm warns about `install-scripts` for esbuild; it does not block rendering.
- Linux is not tested yet.
