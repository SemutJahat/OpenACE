import type { PlanItem } from "./api"

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]

function shortDate(iso: string): string {
  const [y, m, d] = iso.split("-").map(Number)
  if (!y || !m || !d || m > 12) return iso
  return `${MONTHS[m - 1]} ${d}, ${y}`
}

/** The schedule line of a calendar item: its tone and text, or null when it is not planned. */
export function scheduleLine(item: PlanItem): { tone: "muted" | "warn" | "error"; text: string } | null {
  switch (item.scheduleState) {
    case "scheduled":
      return { tone: "muted", text: item.dueDate ? `Scheduled ${shortDate(item.dueDate)}` : "Scheduled" }
    case "waiting":
      return { tone: "muted", text: "Waiting for its turn" }
    case "off":
      return { tone: "warn", text: "Auto schedule is off" }
    case "error":
      return { tone: "error", text: `Couldn't schedule: ${item.scheduleError}` }
    default:
      return null
  }
}
