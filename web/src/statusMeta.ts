// One source for status colors and icons. Labels come from board.ts so they stay
// identical to the rest of the UI. Class strings are written out in full so
// Tailwind's scanner finds them; don't build them from parts.
import {
  CheckCircledIcon,
  CircleIcon,
  ClockIcon,
  CrossCircledIcon,
  ExclamationTriangleIcon,
  EyeOpenIcon,
  FileIcon,
  QuestionMarkCircledIcon,
  UpdateIcon,
} from "@radix-ui/react-icons"
import { COLUMNS, productionStatusLabel, type Column } from "./board"

/** Any Radix icon component (they all share one type). */
export type StatusIcon = typeof CircleIcon

export interface StatusMeta {
  /** Label shown to the owner. */
  label: string
  /** Radix icon component, e.g. `<meta.icon className="size-3.5" />`. */
  icon: StatusIcon
  /** Text color, for an icon or a count on its own. */
  text: string
  /** Colored chip: tinted background, text and border (column headers, rails). */
  chip: string
  /** Solid background for a small dot (`size-2 rounded-full`). */
  dot: string
  /** Badge colors, for a shadcn Badge with variant="outline" (see StatusBadge). */
  badge: string
}

export const COLUMN_META: Record<Column, StatusMeta> = {
  backlog: {
    label: "",
    icon: CircleIcon,
    text: "text-zinc-400",
    chip: "bg-zinc-500/15 text-zinc-300 border-zinc-500/30",
    dot: "bg-zinc-400",
    badge: "bg-zinc-500/15 text-zinc-300 border-zinc-500/30",
  },
  antre: {
    label: "",
    icon: ClockIcon,
    text: "text-slate-400",
    chip: "bg-slate-500/15 text-slate-300 border-slate-500/30",
    dot: "bg-slate-400",
    badge: "bg-slate-500/15 text-slate-300 border-slate-500/30",
  },
  dikerjakan: {
    label: "",
    icon: UpdateIcon,
    text: "text-blue-400",
    chip: "bg-blue-500/15 text-blue-300 border-blue-500/30",
    dot: "bg-blue-400",
    badge: "bg-blue-500/15 text-blue-300 border-blue-500/30",
  },
  butuh_kamu: {
    label: "",
    icon: ExclamationTriangleIcon,
    text: "text-amber-400",
    chip: "bg-amber-500/15 text-amber-300 border-amber-500/30",
    dot: "bg-amber-400",
    badge: "bg-amber-500/15 text-amber-300 border-amber-500/30",
  },
  review: {
    label: "",
    icon: EyeOpenIcon,
    text: "text-violet-400",
    chip: "bg-violet-500/15 text-violet-300 border-violet-500/30",
    dot: "bg-violet-400",
    badge: "bg-violet-500/15 text-violet-300 border-violet-500/30",
  },
  selesai: {
    label: "",
    icon: CheckCircledIcon,
    text: "text-emerald-400",
    chip: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
    dot: "bg-emerald-400",
    badge: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
  },
  gagal: {
    label: "",
    icon: CrossCircledIcon,
    text: "text-red-400",
    chip: "bg-red-500/15 text-red-300 border-red-500/30",
    dot: "bg-red-400",
    badge: "bg-red-500/15 text-red-300 border-red-500/30",
  },
}
for (const c of COLUMNS) COLUMN_META[c.key].label = c.label

const FALLBACK = {
  icon: QuestionMarkCircledIcon,
  text: "text-zinc-400",
  chip: "bg-zinc-500/15 text-zinc-300 border-zinc-500/30",
  dot: "bg-zinc-400",
  badge: "bg-zinc-500/15 text-zinc-300 border-zinc-500/30",
}

/** Meta for a board column key; an unknown key gets neutral zinc and its raw key as label. */
export const columnMeta = (c: string): StatusMeta =>
  (Object.hasOwn(COLUMN_META, c) ? COLUMN_META[c as Column] : undefined) ?? { ...FALLBACK, label: c }

export type ProductionStatus = "active" | "done" | "failed" | "draft"

export const PRODUCTION_STATUS_META: Record<ProductionStatus, StatusMeta> = {
  active: { ...COLUMN_META.dikerjakan, label: productionStatusLabel("active") },
  done: { ...COLUMN_META.selesai, label: productionStatusLabel("done") },
  failed: { ...COLUMN_META.gagal, label: productionStatusLabel("failed") },
  draft: { ...COLUMN_META.backlog, icon: FileIcon, label: productionStatusLabel("draft") },
}

/** Meta for a production status; an unknown status gets neutral zinc and its raw value as label
 * (what productionStatusLabel does too). */
export const productionStatusMeta = (s: string): StatusMeta =>
  (Object.hasOwn(PRODUCTION_STATUS_META, s) ? PRODUCTION_STATUS_META[s as ProductionStatus] : undefined) ?? {
    ...FALLBACK,
    label: s,
  }

/** Session states (Board terminals). The label stays the raw state, as the page shows it today. */
const SESSION_COLORS: Record<string, Omit<StatusMeta, "label">> = {
  starting: { ...COLUMN_META.antre },
  working: { ...COLUMN_META.dikerjakan },
  waiting: { ...COLUMN_META.butuh_kamu },
  done: { ...COLUMN_META.selesai },
  idle: {
    icon: CircleIcon,
    text: "text-cyan-400",
    chip: "bg-cyan-500/15 text-cyan-300 border-cyan-500/30",
    dot: "bg-cyan-400",
    badge: "bg-cyan-500/15 text-cyan-300 border-cyan-500/30",
  },
  exited: { ...COLUMN_META.backlog },
}

export const sessionStateMeta = (s: string): StatusMeta => ({
  ...(Object.hasOwn(SESSION_COLORS, s) ? SESSION_COLORS[s] : FALLBACK),
  label: s,
})

/** Named tones for statuses outside the board (ready/not ready, uploads, assets, Director). */
export type Tone = "neutral" | "slate" | "info" | "success" | "warning" | "danger"

/** Badge colors per tone, for a shadcn Badge with variant="outline". */
export const TONE_BADGE: Record<Tone, string> = {
  neutral: COLUMN_META.backlog.badge,
  slate: COLUMN_META.antre.badge,
  info: COLUMN_META.dikerjakan.badge,
  success: COLUMN_META.selesai.badge,
  warning: COLUMN_META.butuh_kamu.badge,
  danger: COLUMN_META.gagal.badge,
}

/** Text color per tone, for a status shown as plain text. */
export const TONE_TEXT: Record<Tone, string> = {
  neutral: COLUMN_META.backlog.text,
  slate: COLUMN_META.antre.text,
  info: COLUMN_META.dikerjakan.text,
  success: COLUMN_META.selesai.text,
  warning: COLUMN_META.butuh_kamu.text,
  danger: COLUMN_META.gagal.text,
}

/** Badge for a two-way status: emerald when ready/set/passed, amber when not yet. */
export const readyBadge = (ok: boolean): string => (ok ? TONE_BADGE.success : TONE_BADGE.warning)

/** Badge for an agent card. An installed agent with a note still needs something (a Google account for
 * the Gemini bridge), so it is not shown as ready. */
export function agentBadge(a: { installed: boolean; version: string; note?: string }): { label: string; badge: string } {
  if (!a.installed) return { label: "Not installed", badge: readyBadge(false) }
  if (a.note) return { label: "Needs a Google account", badge: TONE_BADGE.warning }
  return { label: `Installed · v${a.version}`, badge: readyBadge(true) }
}

const toneOf = (map: Record<string, Tone>, key: string, fallback: Tone = "neutral"): Tone =>
  Object.hasOwn(map, key) ? map[key] : fallback

const DIRECTOR_STATES: Record<string, { label: string; tone: Tone }> = {
  running: { label: "Running", tone: "info" },
  ended: { label: "Stopped", tone: "neutral" },
}

/** Director state badge; undefined when no badge is shown (not started, or unknown). */
export const directorStateMeta = (s: string): { label: string; badge: string } | undefined => {
  if (!Object.hasOwn(DIRECTOR_STATES, s)) return undefined
  const d = DIRECTOR_STATES[s]
  return { label: d.label, badge: TONE_BADGE[d.tone] }
}

const UPLOAD_TONES: Record<string, Tone> = { queued: "slate", uploading: "info", done: "success", failed: "danger" }

/** Badge colors for a YouTube upload status (labels come from uploadStatusLabel). */
export const uploadStatusBadge = (s: string): string => TONE_BADGE[toneOf(UPLOAD_TONES, s)]

const ASSET_TONES: Record<string, Tone> = { draft: "neutral", active: "success", archived: "warning" }

/** Badge colors for an asset status (labels come from statusLabel). */
export const assetStatusBadge = (s: string): string => TONE_BADGE[toneOf(ASSET_TONES, s)]
