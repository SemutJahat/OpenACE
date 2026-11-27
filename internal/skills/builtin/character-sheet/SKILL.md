---
name: character-sheet
description: "Use when creating or reusing a character so the face and outfit stay consistent across all scenes, starting from the owner's reference images."
---
# Character sheet

## Steps
1. Always search the asset library first before creating a new character:
   `openace asset search "<keyword>" --kind character`
2. If one fits, lock its version to this production: `openace asset use <id>`. The output contains `dir`, the folder where the asset files were copied. Use the files in that folder as `--ref` and do not recreate them.
3. If there is none yet, gather references from the owner (files in the production folder or the brief) and write a fixed description: age, hair, outfit, colors, distinguishing features.
4. Make the main image (front pose, plain background):
   `openace image --prompt "<fixed description>, front pose, plain white background" --out design/char-main.png --size 1080x1920`
   Add `--ref <file>` only for files that really exist: files in the `dir` folder from `asset use`, or files you made yourself.
5. Make pose and expression variations (side, happy, surprised, walking) with `--ref design/char-main.png` so the face stays the same.
6. Save the best result to the library:
   `openace asset save --kind character --name "<character name>" --tags character,<style> design/char-main.png`
   The asset is saved as a draft until the owner activates it.

## Waiting time
`openace image` can take up to 10 minutes. Run it with a long command timeout (e.g. Bash timeout 660000 ms). If the command is cut off, first check `openace artifact list` or whether the output file already exists before retrying.

## Output
- `design/char-main.png` and `design/char-<pose>.png`.
- A "Characters" section in `design/style.md`: the fixed description + the list of reference files. Write this file also when you use an existing asset.

## Consistency rules
- Every scene prompt repeats the fixed description word for word, plus `--ref design/char-main.png`.
- One change per variation (pose or expression, not both at once).
- Reject results where the face, the number of fingers, or the outfit color differs; retry with a tighter prompt and the same reference.
- Do not imitate real people or copyrighted characters unless the owner supplies the reference.

## Finish
`openace artifact put design/style.md`
`openace report --outcome done --note "character <name> ready, N poses"`
