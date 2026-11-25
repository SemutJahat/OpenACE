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
