import type { Plan, PlanItem } from "./api"

const pad = (n: number) => String(n).padStart(2, "0")

function parse(date: string): Date {
  const [y, m, d] = date.split("-").map(Number)
  return new Date(y, m - 1, d)
}

function fmt(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export const MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
]

const DAY_LONG = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"]

/** "Tuesday, November 24, 2026" from a YYYY-MM-DD string, local date. */
export function formatDateLong(date: string): string {
  const d = parse(date)
  return `${DAY_LONG[d.getDay()]}, ${MONTH_NAMES[d.getMonth()]} ${d.getDate()}, ${d.getFullYear()}`
}

export const DAY_NAMES = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]

export function addDays(date: string, n: number): string {
  const d = parse(date)
  d.setDate(d.getDate() + n)
  return fmt(d)
}

/** The local calendar date, not the UTC one. */
export function todayISO(now: Date = new Date()): string {
  return fmt(now)
}

/** Full Monday-first weeks covering the month. */
export function monthGrid(year: number, month0: number): string[][] {
  const first = new Date(year, month0, 1)
  const offset = (first.getDay() + 6) % 7
  const daysInMonth = new Date(year, month0 + 1, 0).getDate()
  const weeks = Math.ceil((offset + daysInMonth) / 7)
  const start = fmt(new Date(year, month0, 1 - offset))
  return Array.from({ length: weeks }, (_, w) => Array.from({ length: 7 }, (_, d) => addDays(start, w * 7 + d)))
}

export function inMonth(date: string, year: number, month0: number): boolean {
  const d = parse(date)
  return d.getFullYear() === year && d.getMonth() === month0
}

export function groupByDate(items: PlanItem[]): Map<string, PlanItem[]> {
  const m = new Map<string, PlanItem[]>()
  for (const it of items) {
    const list = m.get(it.date)
    if (list) list.push(it)
    else m.set(it.date, [it])
  }
  return m
}

export function splitCards<T>(items: T[], max = 3): { shown: T[]; more: number } {
  return { shown: items.slice(0, max), more: Math.max(0, items.length - max) }
}

export const PERSONA_COLORS = [
  "bg-sky-500/20 text-sky-200 border-sky-500/40",
  "bg-violet-500/20 text-violet-200 border-violet-500/40",
  "bg-pink-500/20 text-pink-200 border-pink-500/40",
  "bg-orange-500/20 text-orange-200 border-orange-500/40",
  "bg-teal-500/20 text-teal-200 border-teal-500/40",
  "bg-lime-500/20 text-lime-200 border-lime-500/40",
  "bg-indigo-500/20 text-indigo-200 border-indigo-500/40",
  "bg-rose-500/20 text-rose-200 border-rose-500/40",
]

export function personaColor(id: string): string {
  let h = 0
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) >>> 0
  return PERSONA_COLORS[h % PERSONA_COLORS.length]
}

/** 0-based column span of a plan's range inside one week, or null when they do not overlap. */
export function ribbonDays(plan: Pick<Plan, "startDate" | "endDate">, week: string[]): { from: number; to: number } | null {
  const idx = week.map((d, i) => (d >= plan.startDate && d <= plan.endDate ? i : -1)).filter((i) => i >= 0)
  return idx.length === 0 ? null : { from: idx[0], to: idx[idx.length - 1] }
}
