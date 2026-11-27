---
name: content-planning
description: "Use when drafting a content plan for the next few days for one brand persona: a title and goal per slot, without repeating old titles, then saving it with plan save."
---
# Content planning

Work from the material in the `plan/` folder, then save the plan and write the report.

## Steps
1. **Read the material.** Read `brief.md` (the owner's direction), `plan/persona.md`, `plan/copywriting.md`, `plan/visual.md`, and `plan/slots.json` containing `[{"date": "YYYY-MM-DD", "count": N}]`. Each date must have exactly `count` items, no more and no fewer.
2. **Understand the persona.** Pick up the language, voice, audience, and topics of the brand from `plan/persona.md`.
3. **Optional: research topics that are relevant right now.** Only if it helps, look up current topics with your own web search. Write anything only inside this job's folder. Skip this step if the persona and the owner's direction are enough.
4. **Write the titles and goals.** Each item has a `title` and a `goal`.
   - `title` (1-150 characters) follows the hook pattern from `plan/copywriting.md`, and matches the style in `plan/visual.md`.
   - `goal` (1-500 characters) states what the viewer understands or does after watching.
   - Write both in the persona's language, not the language of this skill.
5. **Vary the topics and avoid old titles.** Vary topics across days and across slots on the same day. `plan/previous.md` holds the titles already used by other plans for this persona (it may be empty or missing). A new title must not equal a title there, or another title in this plan. Titles are compared ignoring case and ignoring extra spaces.
6. **Write and save `plan/plan.json`:**
   ```json
   [{"date": "YYYY-MM-DD", "title": "...", "goal": "..."}]
   ```
   Use the dates exactly as in `slots.json`, one object per item. Then run `openace plan save --file plan/plan.json`. The server checks strictly: the number of items per date, dates out of range, duplicate titles, and length limits. If it is rejected, read the message, fix `plan/plan.json`, and run the same command again until it passes.
7. **Report.** After `plan save` succeeds: `openace report --outcome done --note "content plan saved"`.

## Rules
- Do not invent dates outside `slots.json`.
- The goal must be specific to one piece of content, not a general brand goal.
- If the material in `plan/` is incomplete or unreadable, report blocked with the reason.
