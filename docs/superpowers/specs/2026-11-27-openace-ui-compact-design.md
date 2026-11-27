# OpenACE web UI: compact and responsive (design)

Date: 2026-11-27. Status: approach A approved by the owner.

## Intent

Make the web UI denser while keeping it informative, and make it work from a 375 px phone up to desktop. The owner uses OpenACE locally, sometimes from a phone on the same network, and today every page overflows on a phone.

## Goals

- No horizontal page scroll at 375 px on any page, dialog or sheet.
- More content per screen on desktop (roughly one more card row on Roles/Skills/Teams).
- One consistent density across pages, set in shared components.

## Non-goals

- No behaviour, API or data changes. No text changes except shorter labels; any new text is English.
- No light theme or visual rebrand.
- No rewrites of components owned by sibling sessions (Credentials, ImageEngines, Voice, the Google Drive tab, `internal/visual` UI): class-only touches there.

## Anti-goals

- Hiding information to save space (truncating without a `title`, dropping status or counts).
- Inner horizontal scroll replacing page scroll is fine only for genuinely wide things (the board, the calendar, the tab strip).

## Audit summary

See the shared notes (`ui-compact-audit.md`). Root cause at 375 px: the fixed 240 px sidebar leaves ~135 px for content. Secondary: page header actions never wrap, a few fixed-width inputs, the Agents tab strip, and sheets with fixed pixel widths.

## Approaches

- **A, picked:** a responsive shell plus density set in shared components, then class-only fixes per page. Uniform result, few files touched; the `Card` change reaches components of other sessions, but only as styling, and every caller is checked.
- **B:** fixes per page only, shared components untouched. Lower risk for shared parts, but many more files (more conflicts with sibling sessions) and uneven density.
- Bottom tab bar on phones: rejected, 12 pages do not fit.

## Design

### Shell (`App.tsx`)

- Below 768 px (`< md`): a 48 px top bar with a menu button, logo and name; the navigation opens as a left `Sheet` drawer and closes on pick. The needs-you count shows on the menu button as a dot when anything needs the owner.
- 768–1023 px (`md`): a 56 px icon rail; labels as tooltips; the needs-you count as a small badge on the icon.
- 1024 px and up (`lg`): the full sidebar, narrowed from 240 to 224 px; nav items 32 px tall.
- One nav list component renders all three, so items, badges and `aria-current` stay identical.
- `main`: `p-4` on phones, `p-6` from `lg`.

### Density (shared components)

- `Card`: vertical padding and gap 24 → 16 px; `CardHeader`/`CardContent`/`CardFooter` horizontal padding 24 → 16 px. Callers that already override (`p-0`, `gap-0`, `px-4`) keep their look.
- `PageHeader`: title 24 → 20 px, bottom margin 24 → 16 px; on narrow screens actions wrap under the title instead of overflowing.
- Card grids on pages: `gap-4` → `gap-3`.
- `TabsList`: scrolls horizontally when it does not fit, instead of widening the page.
- `SheetContent` / `DialogContent`: never wider than the viewport (`max-w-[calc(100vw-…)]` where a page sets a fixed width).

### Per page (classes only)

- Fixed-width inputs and selects become full width on phones and keep their width from `sm`.
- Header action groups wrap.
- Sheets with `w-[640px]` and similar get `w-full sm:w-[640px]`.

## Left to the builder

Exact class choices per page, as long as the audit at 375/768/1280 shows no page overflow and density matches the numbers above. Before/after screenshots of the main pages go with the PR.
