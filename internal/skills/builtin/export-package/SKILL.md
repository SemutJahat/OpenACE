---
name: export-package
description: "Use when assembling the export package per platform: write post.json (title, description, caption, hashtags) within the platform's limits, then run export pack."
---
# Export package

You prepare the text and the ready-to-upload package for each platform. You upload nothing: the owner does the uploading.

## Steps
1. Read the brief, the script in `script/`, `review.json`, and the `platform-specs` skill.
2. Decide the target platforms from the `Target platforms:` line in the Production section of `openace task show` (it is also in the task prompt and in the production rules). If that line is missing, the production has not chosen a platform; use the defaults:
   - video: `youtube-shorts`, `instagram`, `facebook`, `tiktok`
   - carousel: `instagram`, `facebook`, `tiktok`

   A carousel production (no video) skips `youtube-shorts` even if that platform was chosen; write in the report note that `youtube-shorts` was skipped because there is no video.
3. For each platform, write `export/<platform>/post.json` (format below) with text that suits that platform's character. The hook goes in the first sentence.
4. Run `openace export pack --platform <id>` for each platform. This command checks `post.json`, checks the video duration, then copies the video or slides, writes the text, subtitles (if there is an alignment), and `files.json` to `export/<platform>/`.

Platform IDs: `youtube-shorts`, `instagram`, `facebook`, `tiktok`.

## Media for `export pack`
- `--video <file>`: defaults to `renders/video.mp4` if it exists. Use this flag when the render is not named `renders/video.mp4`.
- `--slides <glob>`: defaults to `slides/*.png` if any match. At most 20 slides, sorted by name.
- `--alignment <file>`: defaults to `audio/alignment.json` if it exists; used for subtitles.
- At least one media item must exist, otherwise: `no video or slides to pack`.
- `youtube-shorts` must have a video; without one: `the youtube-shorts package needs a video`.

Example: `openace export pack --platform youtube-shorts --video renders/final.mp4`

## Package contents in `export/<platform>/`
- `youtube-shorts`: `video.mp4`, `title.txt`, `description.txt`, `tags.txt`, `subtitles.srt` (only if the alignment exists), `files.json`.
- `instagram`, `tiktok`, `facebook`: `video.mp4` and/or `slide-01.png`, `slide-02.png`, and so on, `caption.txt`, `files.json`.
- `post.json` stays in the package. All other files are rewritten by `export pack`.

## `post.json` format
At most 64 KiB, UTF-8. Other fields are rejected. Length is counted in characters (runes).

### `youtube-shorts`
```json
{
  "title": "Why is the sky blue?",
  "description": "A short answer in 30 seconds.\n\nSource: NASA.",
  "tags": ["science", "sky", "shorts"]
}
```
- `title` is required, 1 to 100 characters.
- `description` at most 5000 bytes.
- Do not use `<` or `>` in `title` or `description`.
- Each tag is 1 to 100 characters and has no comma. The length of all tags plus one per separator is at most 500.

### `instagram`, `tiktok`, `facebook`
```json
{
  "caption": "Why is the sky blue? Here is the answer.",
  "hashtags": ["science", "sky", "funfacts"]
}
```
- `caption` is required and not empty.
- Write hashtags without `#`. Each hashtag is 1 to 100 characters and has no space, comma, or `#`.
- The length of `caption` + two newlines + hashtags (each given a `#`, separated by spaces) is at most 2200 characters.
- Instagram: at most 30 hashtags.

## Maximum video duration (seconds)
`youtube-shorts` 180, `instagram` 180, `facebook` 90, `tiktok` 600. A longer video is rejected and not trimmed; ask the Composer or Scriptwriter to shorten it.

## If pack rejects
An error of the form `post.json is invalid: title is longer than 100 characters` names the field and its limit. Fix `post.json` according to that message, then run `export pack --platform <id>` again. Repeat until it succeeds; a package counts as done only when pack succeeds.

## Rules
- Do not upload to any platform and do not send anything outside.
- Do not edit package files other than `post.json`: `video.mp4`, `slide-*.png`, `caption.txt`, `title.txt`, `files.json`, and the rest are written by `export pack`.
- Do not invent claims that are not in the script or the research.

## Finish
`openace report --outcome done --note "package: youtube-shorts, instagram"` (write the platforms you actually packaged).
