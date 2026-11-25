import type { SetupStep } from "./setup"

const EVENT = "openace:open-production"
let pending: string | null = null

/** Minta halaman Produksi membuka papan produksi id (dari halaman lain). */
export function openProduction(id: string): void {
  pending = id
  window.dispatchEvent(new Event(EVENT))
}

/** Ambil lalu hapus id produksi yang menunggu dibuka. */
export function takePendingProduction(): string | null {
  const id = pending
  pending = null
  return id
}

export const OPEN_PRODUCTION_EVENT = EVENT

export const OPEN_AGENTS_EVENT = "openace:open-agents"

/** Minta aplikasi membuka halaman Agent (dari halaman lain). */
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

/** Take and clear the step openSetup asked for. */
export function takePendingSetupStep(): SetupStep | undefined {
  const step = pendingSetupStep
  pendingSetupStep = undefined
  return step
}

export const OPEN_NEW_PRODUCTION_EVENT = "openace:open-new-production"
let pendingNewProduction = false

/** Ask the app to open the Produksi page with the "Produksi baru" form open. */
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
