---
name: shot-pattern
description: "Use when brief/visual.md has a \"## Shot pattern\" section: cut the storyboard scenes to the pattern's rows, with each scene's pattern row and rebuild route."
---
# Following a Shot pattern

Use only when `brief/visual.md` has a `## Shot pattern` section; otherwise ignore this skill. The pattern comes from a reference video broken down shot by shot. Follow its frame (rhythm, hook, roles, routes, transitions) with this production's own topic, never the reference's content.

## Steps
1. One scene per row of the Sequence table, in order.
2. Scale: factor = narration length (last word's `end` in `audio/alignment.json` plus 0.5 s) divided by the sum of the rows' `seconds`. Each scene's target length is its row's `seconds` times the factor.
3. Cut each scene at the word boundary (a word's `start` in the alignment) closest to its target end. A cut may fall inside a sentence; a word is never split.
4. Keep the reference's rhythm when the lengths differ, then compute the factor again over the rows you use:
   - If the factor is above 1.5 (much more narration), do not stretch: after the last row, repeat rows from the first row that is not the hook, in order, until the factor is 1.5 or less.
   - If the factor is below 0.67 (much less narration), drop rows from the end, never the hook, until the factor is 0.67 or more and every scene holds at least one word.
5. This overrides the 2–6 second and sentence-boundary rules of `storyboard-timing`. Everything else in that skill still applies: times from the alignment, scenes contiguous from 0, `start`/`end`/`durationSec`, `onScreenText` at most 8 words, `narration` exactly as written.
6. Each scene gets two more fields: `"pattern"` (the row number it follows) and `"route"` (`"code"`, `"image"` or `"asset"`, from the row's rebuild route). `visual` takes the row's visual pattern with this topic's subject, plus the row's shot size, camera and transition.

```json
{"scenes":[{"id":"s1","start":0,"end":1.1,"durationSec":1.1,"narration":"Stop scrolling.","onScreenText":"Stop scrolling","visual":"Close-up, hands lift the jar into frame, whip into next","pattern":1,"route":"image"}]}
```

## Rules
- The pattern sets rhythm, narrative roles and routes; the narration and its timing stay this production's own.
- Never name or show the reference's product, person, brand or script.
- The Animator reads `pattern` and `route` (see the shot-pattern-animation skill).
