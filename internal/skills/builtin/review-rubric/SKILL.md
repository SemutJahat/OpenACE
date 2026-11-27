---
name: review-rubric
description: "Use when judging the final result of a production (content, visual, technical) with a fixed rubric, then writing review.json with scores, a pass or revision decision, and the issues per role."
---
# Review rubric

You judge, you do not fix. Your result is one file: `review.json`.

## Steps
1. List the artifacts with `openace artifact list`. Read the brief, `research/research.md`, `script/`, `design/style.md`, the images in `design/`, and the references in `assets/` if there are any.
2. Check the technical side: run `openace render probe --in renders/video.mp4` (for a carousel, probe one file in `slides/`). This command prints the duration, size, fps, codec, and whether there is audio.
   - A video must have audio. A silent video is a breaking issue.
   - Video ratio is 9:16 (1080x1920). A carousel is 4:5 (1080x1350) or 1:1.
3. Check the visuals: run `openace render frames --in <file>` and look at the contact sheet. Look for cut-off or tiny text, characters that change between scenes, images that stray from `design/style.md` or the references in `assets/`, and unreadable subtitles.
4. Check the content: a hook in the first 3 seconds, claims that have a source in the research, one idea per scene, matches the brief, no copyright problems or harmful claims.
5. Score each aspect from 1 to 5, then decide.

## Aspects
| Aspect | What is checked |
|---|---|
| isi (content) | matches the brief, strong hook, sourced claims, clear flow |
| visual | consistent with the style and references, same characters, text readable and not cut off |
| teknis (technical) | has audio, correct ratio, file plays |

## Decision
- `lolos` (pass): every aspect scores 3 or higher and there is no breaking issue (no sound, cut-off text, wrong ratio).
- `revisi` (revision): anything else. There must be at least one issue with a role that can fix it.
- Duration is not a reason for `revisi`. Write the duration in the report only.

## Output: `review.json`
```json
{
  "decision": "revisi",
  "scores": {"isi": 4, "visual": 2, "teknis": 5},
  "issues": [
    {"role": "designer", "target": "design/s3.png", "problem": "character differs from the reference", "fix": "recreate s3 with --ref assets/<id>/ref.png"}
  ]
}
```
- `decision` is only `lolos` or `revisi`.
- `scores` must contain `isi`, `visual`, and `teknis`, each an integer from 1 to 5.
- Every issue has `role`, `problem`, and `fix` filled in; `target` may be left empty. One role per issue: if the problem sits in two roles, write two issues.
- `role` uses the ID of a role that has a task in this production (e.g. `scriptwriter`, `designer`, `narrator`, `composer`), never `reviewer`.
- `target` points to the exact file and part; `fix` explains how to fix it.
- Maximum 256 KiB.

## Rules
- Do not change files that belong to other roles.
- Write only what you checked. If this is a re-review, first check whether the problems in the previous review were fixed.

## Finish
`openace artifact put review.json`
`openace report --outcome done --note "review: <lolos or revisi>"`
