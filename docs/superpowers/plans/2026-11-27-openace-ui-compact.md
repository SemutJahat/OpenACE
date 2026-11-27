# OpenACE UI Compact Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make every page of the web UI denser and free of horizontal page scroll from 375 px to desktop.

**Architecture:** A responsive shell in `App.tsx` (drawer below `md`, icon rail at `md`, full sidebar from `lg`), density set once in shared components (`Card`, `PageHeader`, `TabsList`), then class-only fixes per page for fixed widths.

**Tech Stack:** React 19, Tailwind v4, shadcn/ui on `radix-ui`, Radix Icons, Vite, vitest.

**Spec:** `docs/superpowers/specs/2026-11-27-openace-ui-compact-design.md`

## Global Constraints

- No behaviour, API or data changes. Text changes only to shorten labels; new text is English.
- Components owned by sibling sessions (`Credentials.tsx`, `ImageEngines.tsx`, `Voice.tsx`, the Google Drive tab in `Agents.tsx`): class-only edits.
- Don't touch `.github/workflows/release.yml` or README.
- Never stage `.DS_Store`, `.claude/`, `web/tsconfig.tsbuildinfo`; after `npm run build`, `git checkout web/dist/.gitkeep`.
- Commit and push only when the owner asks.
- Commits: English conventional commits ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

- A drawer left open while the window grows past `md` must not leave an overlay stuck on screen (close it on nav pick and when the breakpoint changes).
- Long names (role, production, persona) must truncate with a `title`, not push cards wider than the viewport.
- Sheets and dialogs opened at 375 px must fit the viewport, including the Setup overlay.
- The board and the calendar may scroll inside themselves at 375 px, but the page (`main`) must not.
- Keyboard: the menu button and rail icons need accessible names (`aria-label` = the page label) and `aria-current`.

The test for all of the above is the overflow audit (below) plus a visual check at each width.

**Overflow audit:** in the preview at each width, click every nav item and check `main.scrollWidth <= main.clientWidth` and `document.documentElement.scrollWidth <= innerWidth`. Expected at 375, 768 and 1280: no page fails.

---

### Task 1: Responsive shell

**Files:**
- Modify: `web/src/App.tsx`

**Interfaces:**
- Produces: `NavList({ page, onPick, needsYou, compact }: { page: Page; onPick: (p: Page) => void; needsYou: Partial<Record<Page, number>>; compact?: boolean })` (local to `App.tsx`). `compact` renders the 56 px icon rail with tooltips.

- [ ] Step 1: Extract the current nav markup into `NavList`; full mode keeps labels and badges, items `h-8`, sidebar `w-56`.
- [ ] Step 2: Layout: `<aside>` full sidebar `hidden lg:flex`; icon rail `hidden md:flex lg:hidden w-14`; below `md` a `h-12` top bar with a menu `Button` (`aria-label="Open navigation"`, amber dot when any needs-you count > 0) opening a left `Sheet` with the full `NavList`; picking closes it.
- [ ] Step 3: `main` becomes `p-4 lg:p-6`; the shell is `flex-col md:flex-row`.
- [ ] Step 4: Run `npx tsc -b` (from `web/`). Expected: no errors. Check the drawer and rail at 375 and 768 in the preview.
- [ ] Step 5: Commit message when the owner asks: `feat(web): responsive app shell with drawer and icon rail`.

### Task 2: Shared density

**Files:**
- Modify: `web/src/components/ui/card.tsx`, `web/src/components/app/PageHeader.tsx`, `web/src/components/ui/tabs.tsx`, `web/src/components/ui/sheet.tsx`, `web/src/components/ui/dialog.tsx`

- [ ] Step 1: `Card` `gap-6 py-6` → `gap-4 py-4`; `CardHeader`/`CardContent`/`CardFooter` `px-6` → `px-4`, `[.border-b]:pb-6` → `pb-4`, footer `[.border-t]:pt-6` → `pt-4`.
- [ ] Step 2: `PageHeader`: `mb-4 flex flex-wrap items-start justify-between gap-x-4 gap-y-2`; title `text-xl`; actions `flex flex-wrap items-center gap-2` (no `shrink-0`).
- [ ] Step 3: `TabsList` (horizontal): `max-w-full overflow-x-auto` so it scrolls instead of widening the page.
- [ ] Step 4: `SheetContent` side right/left gets `max-w-full`; `DialogContent` keeps shadcn's `max-w-[calc(100%-2rem)]` (check it is there).
- [ ] Step 5: Check every caller of `Card` that sets `p-`/`py-`/`gap-` still looks right (grep `<Card ` and `CardContent className`); run `npx tsc -b`.
- [ ] Step 6: Commit message when the owner asks: `style(web): denser cards, page header and tabs`.

### Task 3: Per-page fixes

**Files (classes only):**
- `pages/Copywriting.tsx:227`, `pages/Visual.tsx:324` (`w-56` search → `w-full sm:w-56`, wrapper wraps)
- `pages/Assets.tsx:348` (`w-64` → `w-full sm:ml-auto sm:w-64`)
- `pages/Setup.tsx:590,612`, `components/ToolSettings.tsx:96,115` (`min-w-40`/`w-56` → `w-full sm:w-56`)
- `pages/Roles.tsx:284`, `pages/Assets.tsx:417` (`w-[560px]` → `w-full sm:w-[560px]`), `pages/Teams.tsx:340` (640), `pages/Skills.tsx:183` (720)
- `pages/ContentPlanner.tsx:173` (`min-w-32` → `min-w-24 sm:min-w-32`) and its toolbar wraps
- `pages/Agents.tsx`: the stray overflow (find it with the audit), tab strip from Task 2
- Card grids in pages: `gap-4` → `gap-3`
- Anything else the audit reports at 375.

- [ ] Step 1: Apply the fixes above.
- [ ] Step 2: Run the overflow audit at 375, 768, 1280. Expected: no failures. Fix what remains.
- [ ] Step 3: Open each sheet/dialog reachable without side effects at 375 (Roles, Teams, Skills, Assets editors; New production; Setup). Expected: fits the viewport.
- [ ] Step 4: Run `npx tsc -b` and `npx vitest run`. Expected: both pass.
- [ ] Step 5: Commit message when the owner asks: `style(web): fit pages and sheets to phone widths`.

### Task 4: Screenshots and PR

- [ ] Step 1: After screenshots of Productions, board, Roles and Agents at 375 and 1280 into the shared notes folder (`ui-compact-screens/after/`).
- [ ] Step 2: `git fetch && git rebase origin/main`; re-run `npx tsc -b` and `npx vitest run`.
- [ ] Step 3: Push and open the PR only when the owner asks; never merge.
