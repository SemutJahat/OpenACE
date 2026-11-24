// Pure view logic for the production board (kanban). Kept out of the
// components so it can be tested in the node test environment.
import { canAnswer, COLUMNS, waitingInTerminal, type Column, type TaskInfo } from "./board"

/**
 * The short status line on a task card, next to the colored dot. It says what
 * the card waits for, in the owner's words.
 */
export function cardStatusText(t: TaskInfo): string {
  if (t.pendingReview) return "Menunggu keputusan revisi"
  if (t.awaitingApproval) return "Menunggu persetujuan akhir"
  if (waitingInTerminal(t)) return "Menunggu di terminal"
  if (t.status === "needs_you") return canAnswer(t) ? "Menunggu jawabanmu" : "Butuh tindakanmu"
  switch (t.column) {
    case "review":
      return "Sedang mereview"
    case "dikerjakan":
      return "Sedang bekerja"
    case "antre":
      return "Menunggu giliran"
    case "selesai":
      return "Selesai"
    case "gagal":
      return "Gagal"
    case "backlog":
      return "Belum dimulai"
  }
  return t.status
}

/** The card's dot pulses while an agent is actively working on it. */
export const cardIsBusy = (t: TaskInfo) => t.status === "running" && !waitingInTerminal(t)

export interface BoardProgress {
  done: number
  total: number
  /** Whole percent of done/total; 0 for an empty board. */
  percent: number
}

/** Board progress: cards in Selesai out of all cards. */
export function boardProgress(tasks: TaskInfo[]): BoardProgress {
  const total = tasks.length
  const done = tasks.filter((t) => t.column === "selesai").length
  return { done, total, percent: total ? Math.round((done / total) * 100) : 0 }
}

/** Cards that need the owner (the Butuh kamu column), in board order. */
export const attentionTasks = (tasks: TaskInfo[]) => tasks.filter((t) => t.column === "butuh_kamu")

/** Manual collapse choices; a column without an entry follows its default. */
export type CollapseOverrides = Partial<Record<Column, boolean>>

/** An empty column starts collapsed into a rail; a column with cards starts open. */
export const collapsedByDefault = (count: number) => count === 0

/** Which columns show as a rail: the manual choice wins, otherwise empty ones. */
export function collapsedColumns(grouped: Record<Column, TaskInfo[]>, overrides: CollapseOverrides): Record<Column, boolean> {
  const out = {} as Record<Column, boolean>
  for (const c of COLUMNS) out[c.key] = overrides[c.key] ?? collapsedByDefault(grouped[c.key]?.length ?? 0)
  return out
}

/**
 * A real tool progress percent for a card (render, fetch, transcribe), or
 * undefined. Only running tasks with a progress event have one; nothing is
 * ever made up.
 */
export function taskPercent(t: TaskInfo, byTask: Record<string, { stage: string; percent: number }>): number | undefined {
  if (t.status !== "running") return undefined
  const p = byTask[t.id]
  return p ? p.percent : undefined
}

/** Tabs of the task Sheet; Review only for a reviewer task. */
export type TaskTab = "ringkasan" | "terminal" | "artefak" | "riwayat" | "review"
export function taskTabs(t: TaskInfo): TaskTab[] {
  const tabs: TaskTab[] = ["ringkasan", "terminal", "artefak", "riwayat"]
  if (t.roleId === "reviewer") tabs.push("review")
  return tabs
}
