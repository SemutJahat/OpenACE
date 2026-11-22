import { COLUMNS } from "./board"

type Counts = Record<string, number> | null | undefined

/** Jumlah kartu di satu kolom; nilai negatif atau bukan angka dianggap 0. */
const count = (c: Counts, key: string) => {
  const n = c?.[key]
  return typeof n === "number" && n > 0 ? n : 0
}

export const totalTasks = (c: Counts) => (c ? Object.keys(c).reduce((sum, k) => sum + count(c, k), 0) : 0)

export const needsYouCount = (c: Counts) => count(c, "butuh_kamu")

/** Selesai / total kartu; percent dibulatkan 0..100 dan 0 kalau belum ada kartu. */
export function progressFraction(c: Counts): { done: number; total: number; percent: number } {
  const total = totalTasks(c)
  const done = count(c, "selesai")
  return { done, total, percent: total === 0 ? 0 : Math.round((done / total) * 100) }
}

/** Hitungan per kolom yang tidak nol, urutan kolom papan. */
export function columnCounts(c: Counts): { key: string; label: string; n: number }[] {
  return COLUMNS.map((col) => ({ key: col.key, label: col.label, n: count(c, col.key) })).filter((x) => x.n > 0)
}

/** Waktu relatif singkat dalam bahasa Indonesia, mis. "3 menit lalu". Tanggal tak valid memberi "". */
export function relativeTime(iso: string, now: number = Date.now()): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return ""
  const s = Math.max(0, Math.floor((now - t) / 1000))
  if (s < 60) return "baru saja"
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} menit lalu`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h} jam lalu`
  const d = Math.floor(h / 24)
  if (d < 30) return `${d} hari lalu`
  const mo = Math.floor(d / 30)
  if (mo < 12) return `${mo} bulan lalu`
  return `${Math.floor(d / 365)} tahun lalu`
}
