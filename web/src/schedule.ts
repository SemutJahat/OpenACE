import type { PlanItem } from "./api"

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"]

function shortDate(iso: string): string {
  const [y, m, d] = iso.split("-").map(Number)
  if (!y || !m || !d || m > 12) return iso
  return `${d} ${MONTHS[m - 1]} ${y}`
}

/** The schedule line of a calendar item: its tone and Indonesian text, or null when it is not planned. */
export function scheduleLine(item: PlanItem): { tone: "muted" | "warn" | "error"; text: string } | null {
  switch (item.scheduleState) {
    case "scheduled":
      return { tone: "muted", text: item.dueDate ? `Dijadwalkan ${shortDate(item.dueDate)}` : "Dijadwalkan" }
    case "waiting":
      return { tone: "muted", text: "Menunggu giliran" }
    case "off":
      return { tone: "warn", text: "Jadwal otomatis mati" }
    case "error":
      return { tone: "error", text: `Gagal dijadwalkan: ${item.scheduleError}` }
    default:
      return null
  }
}
