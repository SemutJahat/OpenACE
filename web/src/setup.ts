// Types and pure helpers for the onboarding page (pages/Setup.tsx).

export type SetupStep = "data" | "agent" | "profile" | "keys" | "render"
export type StepState = "ready" | "todo" | "skipped"

/** GET /api/setup. */
export type SetupStatus = {
  desktop: boolean
  home: string
  homeHasData: boolean
  productions: number
  steps: Record<SetupStep, StepState>
  finished: boolean
  show: boolean
  reminders: SetupStep[]
}

/** The steps the server tracks; the page adds a sixth, "Selesai", at index STEPS.length. */
export const STEPS: SetupStep[] = ["data", "agent", "profile", "keys", "render"]

/** Index of the first step that is not ready, or STEPS.length (Selesai) when all are. */
export function firstOpenStep(s: SetupStatus): number {
  const i = STEPS.findIndex((step) => s.steps[step] !== "ready")
  return i < 0 ? STEPS.length : i
}

const REQUIRED: SetupStep[] = ["data", "agent", "profile"]

/** Whether Lanjut is allowed: the required steps must be ready; keys and render can be skipped. */
export function canContinue(step: SetupStep, s: SetupStatus): boolean {
  return !REQUIRED.includes(step) || s.steps[step] === "ready"
}

const REMINDERS: Record<SetupStep, string> = {
  data: "Folder data belum dikonfirmasi.",
  agent: "Belum ada agent yang terpasang: produksi belum bisa dijalankan.",
  profile: "Belum ada profil agent: produksi belum bisa dijalankan.",
  keys: "Kunci Gemini belum diisi: suara Gemini dan mesin gambar Gemini belum bisa dipakai.",
  render: "Remotion belum disiapkan: render video belum bisa jalan.",
}

/** The dashboard reminder for a step that is not ready. */
export function reminderText(step: SetupStep): string {
  return REMINDERS[step]
}

/** Whether an agent's install command needs npm, so Node must be installed first. */
export function needsNode(install: string): boolean {
  return /(^|[\s;&|])(npm|npx)\s/.test(install)
}
