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
  /** Why agents' `openace` command could not be set up; "" when it was. */
  commandLinkError: string
  /** A home switch the desktop app accepted is still pending. */
  switching: boolean
  /** Windows: Claude Code is installed but Git for Windows (Git Bash) is not. */
  gitBashMissing: boolean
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

/** The warning shown while agents' `openace` command is not set up. */
export function commandLinkText(err: string): string {
  return `Perintah openace untuk agent gagal disiapkan (${err}). Agent tidak bisa memanggil OpenACE sampai ini diperbaiki; coba buka ulang OpenACE.`
}

export const GIT_BASH_TEXT =
  "Claude Code di Windows butuh Git for Windows (Git Bash). Pasang dari https://git-scm.com/downloads/win, lalu tekan Cek lagi."

export type SwitchResult = "switched" | "failed" | "timeout"

/**
 * Polls the setup status after a home switch was accepted, every interval ms
 * up to tries times. "switched" once the server answers from another home;
 * "failed" once it answers from prevHome with no switch pending, after it
 * went away (the new home failed and the old one came back) or failAfter
 * times in a row (it came back between two polls); "timeout" otherwise.
 */
export async function waitForSwitch(
  prevHome: string,
  get: () => Promise<Pick<SetupStatus, "home" | "switching">>,
  sleep: (ms: number) => Promise<void>,
  { interval = 1000, tries = 60, failAfter = 5 } = {},
): Promise<SwitchResult> {
  let wentAway = false
  let oldHome = 0
  for (let i = 0; i < tries; i++) {
    await sleep(interval)
    let s
    try {
      s = await get()
    } catch {
      wentAway = true
      continue
    }
    if (s.home !== prevHome) return "switched"
    if (s.switching) {
      oldHome = 0
      continue
    }
    oldHome++
    if (wentAway || oldHome >= failAfter) return "failed"
  }
  return "timeout"
}
