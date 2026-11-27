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

/** The steps the server tracks; the page adds a sixth, "Done", at index STEPS.length. */
export const STEPS: SetupStep[] = ["data", "agent", "profile", "keys", "render"]

/** Index of the first step that is not ready, or STEPS.length (Done) when all are. */
export function firstOpenStep(s: SetupStatus): number {
  const i = STEPS.findIndex((step) => s.steps[step] !== "ready")
  return i < 0 ? STEPS.length : i
}

const REQUIRED: SetupStep[] = ["data", "agent", "profile"]

/** Whether Continue is allowed: the required steps must be ready; keys and render can be skipped. */
export function canContinue(step: SetupStep, s: SetupStatus): boolean {
  return !REQUIRED.includes(step) || s.steps[step] === "ready"
}

const REMINDERS: Record<SetupStep, string> = {
  data: "The data folder is not confirmed yet.",
  agent: "No agent is installed yet: productions can't run.",
  profile: "No agent profile yet: productions can't run.",
  keys: "The Gemini key is not set: narration, transcription and the Gemini image engine can't be used yet.",
  render: "Remotion is not set up: video rendering can't run yet.",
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
  return `Couldn't set up the openace command for agents (${err}). Agents can't call OpenACE until this is fixed; try reopening OpenACE.`
}

export const GIT_BASH_TEXT =
  "Claude Code on Windows needs Git for Windows (Git Bash). Install it from https://git-scm.com/downloads/win, then press Check again."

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
