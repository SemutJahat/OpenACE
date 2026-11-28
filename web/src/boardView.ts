// Pure view logic for the production board (kanban). Kept out of the
// components so it can be tested in the node test environment.
import { canAnswer, COLUMNS, waitingInTerminal, type Column, type TaskInfo } from "./board"

/**
 * The short status line on a task card, next to the colored dot. It says what
 * the card waits for, in the owner's words.
 */
export function cardStatusText(t: TaskInfo): string {
  if (t.pendingReview) return "Waiting for your revision decision"
  if (t.awaitingApproval) return "Waiting for your final approval"
  if (waitingInTerminal(t)) return "Waiting in the terminal"
  if (t.status === "needs_you") return canAnswer(t) ? "Waiting for your answer" : "Needs your action"
  if (t.status === "waiting_quota") return "Waiting for quota"
  switch (t.column) {
    case "review":
      return "Reviewing"
    case "dikerjakan":
      return "Working"
    case "antre":
      return "Waiting for its turn"
    case "selesai":
      return "Done"
    case "gagal":
      return "Failed"
    case "backlog":
      return "Not started"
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

/** Board progress: cards in Done out of all cards. */
export function boardProgress(tasks: TaskInfo[]): BoardProgress {
  const total = tasks.length
  const done = tasks.filter((t) => t.column === "selesai").length
  return { done, total, percent: total ? Math.round((done / total) * 100) : 0 }
}

/** Cards that need the owner (the Needs you column), in board order. */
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

/** The extra line on a task that waits for Google quota, or null for any other task. */
export function waitLine(t: TaskInfo, fmt: (iso: string) => string): string | null {
  if (t.status !== "waiting_quota" || !t.waitUntil) return null
  return `Waiting for Google quota, resumes at ${fmt(t.waitUntil)}`
}
