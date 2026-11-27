import type { SetupStep } from "./setup"

const EVENT = "openace:open-production"
let pending: string | null = null

/** Ask the Productions page to open the board of production id (from another page). */
export function openProduction(id: string): void {
  pending = id
  window.dispatchEvent(new Event(EVENT))
}

/** Take and clear the production id waiting to be opened. */
export function takePendingProduction(): string | null {
  const id = pending
  pending = null
  return id
}

export const OPEN_PRODUCTION_EVENT = EVENT

export const OPEN_AGENTS_EVENT = "openace:open-agents"

/** Ask the app to open the Agents page (from another page). */
export function openAgents(): void {
  window.dispatchEvent(new Event(OPEN_AGENTS_EVENT))
}

export const OPEN_SETUP_EVENT = "openace:open-setup"
let pendingSetupStep: SetupStep | undefined

/** Ask the app to open the setup overlay, at step when given (else at the first open step). */
export function openSetup(step?: SetupStep): void {
  pendingSetupStep = step
  window.dispatchEvent(new Event(OPEN_SETUP_EVENT))
}

/** Sent when the setup overlay closes, so pages can reload what it changed. */
export const SETUP_CLOSED_EVENT = "openace:setup-closed"

/** Take and clear the step openSetup asked for. */
export function takePendingSetupStep(): SetupStep | undefined {
  const step = pendingSetupStep
  pendingSetupStep = undefined
  return step
}

export const OPEN_NEW_PRODUCTION_EVENT = "openace:open-new-production"
let pendingNewProduction = false

/** Ask the app to open the Productions page with the "New production" form open. */
export function openNewProduction(): void {
  pendingNewProduction = true
  window.dispatchEvent(new Event(OPEN_NEW_PRODUCTION_EVENT))
}

/** Whether a new-production form is waiting to be opened; clears the request. */
export function takePendingNewProduction(): boolean {
  const want = pendingNewProduction
  pendingNewProduction = false
  return want
}

/** The needs-you hint for a nav badge, e.g. "1 needs you" or "3 need you". */
export function needsYouLabel(n: number): string {
  return `${n} ${n === 1 ? "needs" : "need"} you`
}

/** The sum of the per-page needs-you counts, for the phone menu button's dot. */
export function totalNeedsYou(counts: Record<string, number | undefined>): number {
  return Object.values(counts).reduce<number>((a, n) => a + (n ?? 0), 0)
}
