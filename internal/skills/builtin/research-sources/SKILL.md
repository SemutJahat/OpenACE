---
name: research-sources
description: "Use when gathering content material from papers, stories, news, and recent information while recording sources that can be checked again."
---
# Research and sources

## Steps
1. Restate the topic and angle in one sentence. If the brief is unclear, ask with `openace ask "..."`.
2. Find at least 5 sources of different kinds: a paper or primary data, recent news, an expert explanation, and one opposing source.
3. Record each claim together with its source. Mark a claim without a source `(unverified)`.
4. Prefer the most recent sources. Write the publication date and the date you accessed it.
5. Separate facts, numbers, and opinions. A number must come with its unit and year.
6. Pick the 3 to 5 strongest facts as material for the hook and the body.

## Output: `research/research.md`
```
# Research: <topic>
## Summary (max 5 sentences)
## Key facts
- <fact> (source: [1])
## Suggested story angle
## Open doubts
## Sources
[1] <title>, <publisher>, <publication date>, <url>
```

## Rules
- Never invent sources, numbers, or quotes.
- A direct quote is at most one short sentence; paraphrase the rest.
- Mark content with a clear copyright so the Scriptwriter does not copy it.

## Finish
Save the file, then register it: `openace artifact put research/research.md`.
Report: `openace report --outcome done --note "research done, N sources"`.
