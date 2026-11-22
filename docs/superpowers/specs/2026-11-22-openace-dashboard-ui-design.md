# OpenACE Dashboard UI Redesign

## Why

The owner finds the dashboard confusing, messy, not informative enough, and not interactive. The goal is a dashboard that is easy to scan:
- you can see at a glance what needs your action and how each production is progressing;
- every page follows one consistent pattern;
- each action responds visibly.

The board takes its look from ReUI's "Progress Ring Workflow" kanban block (screenshot from the owner). ReUI blocks are paid (Pro), so nothing is copied from them. The look is rebuilt on shadcn/ui.

## Goals

- One visual system: Tailwind v4, shadcn/ui on Radix primitives, and Radix Icons only.
- Every page uses the same layout pieces: PageHeader, cards, an empty state, and toasts.
- The board has colored column chips with icons and counts, and empty columns that collapse into vertical rails. Cards are informative: agent, status, progress signals and meta icons.
- Detail panels open as a right-hand Sheet, not as panels that swap in and out.
- What needs the owner is always visible: a count in the sidebar, a banner on the board, and a badge on the productions list.

## Non-goals and anti-goals

- No drag-and-drop. Card status is set only by the pipeline engine.
- No backend changes: Go code, endpoints and event types stay as they are.
- No new features: every existing behavior, API call and Indonesian label stays. That includes Setujui, Ulangi, Ekspor, Director, Galeri, Unggah ke YouTube, Sambungkan, Simpan, Hapus, Putuskan, Belum dipaketkan, Dipaketkan, Riwayat/Unggahan sebelumnya and the like. The README and tests refer to these labels.
- No light mode for now. The theme is dark only.

## Constraints

- **Stack:** React 19, Vite 8, TypeScript 7 (path alias `@/*` → `src/*` via `paths`, without `baseUrl`), and Vitest (node environment).
- **Runtime dependencies allowed:**
  - `tailwindcss`, `@tailwindcss/vite`, `tw-animate-css`;
  - `radix-ui`, `@radix-ui/react-icons`;
  - `class-variance-authority`, `clsx`, `tailwind-merge`;
  - `sonner`.
  - Nothing else. In particular no `lucide-react` and no dnd library.
  - The shadcn CLI may run through `npx`, but it is not a dependency. Component code goes in `web/src/components/ui/`, and `components.json` sets `"iconLibrary": "radix"`. Any lucide import in generated components is replaced with Radix Icons.
- **Theme:** shadcn tokens in `web/src/index.css`, with a neutral/zinc palette and `dark` on `<html>`. Status colors come from one map (below).
- **Legacy CSS during migration:** `web/src/styles.css` stays imported inside a CSS layer that sits below Tailwind utilities (`@layer theme, base, legacy, components, utilities;` and `@import "./styles.css" layer(legacy);`). Un-migrated pages keep working, and the old global rules (`button`, `input`) can't override shadcn components. After the migration is done, styles.css is emptied or deleted.
- The build output still goes to `web/dist` and is embedded by `go:embed`. After a build, `web/dist/.gitkeep` must be restored.
- The UI copy is in Indonesian.
- Icon-only buttons get an `aria-label` and a Tooltip.
- Minimum target width is 1280 px (laptop). On a narrower screen the board scrolls horizontally inside its own area, never the whole page.

## Visual system (made in the foundation and used by all pages)

- **App shell:**
  - Sidebar 240 px: the OpenACE logo and grouped navigation, each item with a Radix icon:
    - Kerja: Produksi, Galeri.
    - Kru: Peran, Team, Skill, Aset.
    - Sistem: Agent, Sesi.
  - Produksi shows a badge with the number of "Butuh kamu" cards across all productions, computed from the existing productions list and refreshed from events.
  - The content area scrolls on its own.
- **Shared components** in `web/src/components/app/`:
  - `PageHeader` (title, description, actions on the right).
  - `EmptyState` (icon, title, description, optional action).
  - `StatusBadge` for task columns and production statuses.
  - `AgentAvatar` (initials of the profile/agent name in a colored circle; the color is derived from the name).
  - `ProgressRing` (small SVG, value 0–100).
  - `ConfirmDialog`.
  - `ProgressBar` is reimplemented on shadcn `Progress` with the same props, so existing callers don't break.
- **Status map** (one source, `web/src/statusMeta.ts`, with a vitest test). Board column → label, Radix icon and color:
  - backlog: zinc, `CircleIcon`.
  - antre: slate, `ClockIcon`.
  - dikerjakan: blue, `UpdateIcon`.
  - butuh_kamu: amber, `ExclamationTriangleIcon`.
  - review: violet, `EyeOpenIcon`.
  - selesai: emerald, `CheckCircledIcon`.
  - gagal: red, `CrossCircledIcon`.
  - Production statuses get colors too: active is blue, done is emerald, failed is red, draft is zinc.
- **Feedback:**
  - Every action (Setujui, Ulangi, Simpan, Hapus, start/stop, upload) shows a sonner toast for success or failure.
  - Errors from loading a page appear as a destructive `Alert`.
  - While loading, show `Skeleton`, not the text "Memuat...".
- **Lists/data:** use `Card` for an item with several attributes, and `Table` for rows of the same kind (sessions, assets).

## Pages

- **Produksi:**
  - PageHeader with a "Produksi baru" button that opens a Dialog holding the existing form.
  - A grid of production cards:
    - title, template, StatusBadge;
    - a progress bar (Selesai / total cards);
    - small per-column counts;
    - an amber "N butuh kamu" badge when present;
    - a relative update time.
  - Clicking a card opens the board.
- **Board (kanban):**
  - **Header:**
    - Back button (icon), title, StatusBadge, team name;
    - progress (done/total plus a bar);
    - on the right: "Director" and "Ekspor" buttons with icons. Each opens its own Sheet.
  - **Attention banner:** when there are needs_you cards, show "N kartu butuh kamu" with a button per card that opens its detail.
  - **Columns:**
    - The header is a colored chip with an icon, the label and a count.
    - An empty column defaults to a vertical rail with the label and count; clicking it expands the column.
    - Columns can be collapsed or expanded by hand with a chevron button.
    - Columns are 280 px wide.
  - **Cards:**
    - role name;
    - AgentAvatar plus the profile name and model;
    - a status dot with a short text (e.g., "Menunggu jawabanmu", "Menunggu persetujuan akhir", "Sedang bekerja", "Gagal");
    - a 2-line note;
    - the existing thumbnail;
    - a meta row of icons: attempt count (when > 1), review round (when > 0), duration;
    - a ProgressRing only where a real progress value exists, never a fake number.
    - The selected card gets a ring.
  - **Task detail:** a right-hand Sheet (about 560 px) with Tabs:
    - Ringkasan: status, note, question plus the answer box, actions Setujui and Ulangi (with a note);
    - Terminal;
    - Artefak;
    - Riwayat;
    - Review when the task is a review.
    - All existing functions stay.
  - **Director and Ekspor:** each in its own Sheet with the same content as now, but with shadcn components.
- **Galeri:** a responsive grid of 9:16 cards (video or slide), with the title, StatusBadge and zip links per platform as small buttons that have a download icon.
- **Peran, Team, Skill, Aset:**
  - PageHeader, a list or grid of cards, an editor in a Sheet or Dialog, and an EmptyState.
  - Team keeps FlowEditor; only its look changes.
- **Agent:** Tabs for Profil, Kunci layanan, Mesin gambar, Suara, Remotion, Cloner and YouTube. Each tab is a Card with a title and description. The YouTube secret is still a `type="password"` input.
- **Sesi:** a table of sessions on the left with a StatusBadge for state, and the terminal on the right.

## Approaches considered

1. **Full shadcn migration per page with a foundation layer first (chosen).** A consistent result. The legacy CSS layer lets pages migrate in parallel without breaking each other.
2. **Re-skin the old CSS only.** Faster, but it doesn't add dialogs, sheets, toasts or icons, so it fixes neither the confusion nor the lack of interactivity.
3. **Buy and install the ReUI Pro block.** That needs a paid license, it brings dnd-kit (not needed), and it decides the data model. Rejected.

## What the builder decides

- The exact spacing, the font sizes, and which shadcn component fits each small detail.
- The wording of new short texts (status descriptions, empty states), in natural Indonesian.
