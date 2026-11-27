---
name: storyboard-format
description: "Use when splitting a script into scenes and writing script/storyboard.json with the schema read by the Designer, Narrator, and Composer."
---
# Storyboard format

## Steps
1. Split the script into scenes of 3 to 8 seconds. One scene, one idea.
2. Give sequential `id`s: `s1`, `s2`, and so on.
3. Fill `narration` with the sentences to be read aloud, exactly as in `script/script.md`.
4. Fill `onScreenText` with short on-screen text (max 8 words). It may be empty `""`.
5. Fill `visual` with a description of the image: subject, action, setting, camera angle. Use the character names exactly as in the script.
6. Calculate `durationSec` from the narration word count (2.5 to 3 words per second), then add them up. The total must fit the platform limit (see `platform-specs`).

## Output: `script/storyboard.json`
```json
{
  "scenes": [
    {
      "id": "s1",
      "durationSec": 4,
      "narration": "Did you know honey never spoils?",
      "onScreenText": "Honey never spoils",
      "visual": "Close-up of a honey spoon dripping, warm kitchen background, vertical 9:16"
    }
  ]
}
```
Required fields: `id` (string), `durationSec` (number), `narration` (string), `onScreenText` (string), `visual` (string).

## Rules
- The JSON must be valid and contain only the fields above, no comments.
- Do not put text in `visual` that must appear on screen; that is the job of `onScreenText`.
- The total `durationSec` is matched against the audio by the Narrator, so do not round it carelessly.

## Finish
`openace artifact put script/storyboard.json`
