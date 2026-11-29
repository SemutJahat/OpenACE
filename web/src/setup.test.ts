import { expect, test } from "vitest"
import {
  STEPS,
  canContinue,
  commandLinkText,
  firstOpenStep,
  GIT_BASH_TEXT,
  needsNode,
  reminderText,
  waitForSwitch,
  type SetupStatus,
  type StepState,
} from "./setup"

function status(steps: Partial<Record<(typeof STEPS)[number], StepState>>): SetupStatus {
  return {
    desktop: true,
    home: "/Users/a/.openace",
    homeHasData: false,
    productions: 0,
    steps: { data: "todo", agent: "todo", profile: "todo", keys: "todo", render: "todo", ...steps },
    finished: false,
    show: true,
    reminders: [],
    commandLinkError: "",
    switching: false,
    gitBashMissing: false,
  }
}

test("firstOpenStep jumps to the first step that is not ready", () => {
  expect(firstOpenStep(status({}))).toBe(0)
  expect(firstOpenStep(status({ data: "ready" }))).toBe(1)
  expect(firstOpenStep(status({ data: "ready", agent: "ready", profile: "ready", keys: "skipped" }))).toBe(3)
  expect(
    firstOpenStep(status({ data: "ready", agent: "ready", profile: "ready", keys: "ready", render: "ready" })),
  ).toBe(5)
})

test("canContinue requires data, agent and profile", () => {
  const s = status({ data: "ready", agent: "ready" })
  expect(canContinue("data", s)).toBe(true)
  expect(canContinue("agent", s)).toBe(true)
  expect(canContinue("profile", s)).toBe(false)
  expect(canContinue("profile", status({ profile: "skipped" }))).toBe(false)
  expect(canContinue("keys", s)).toBe(true)
  expect(canContinue("render", s)).toBe(true)
})

test("reminderText has text for every step", () => {
  expect(STEPS.every((s) => reminderText(s).length > 0)).toBe(true)
  expect(reminderText("keys")).toBe("The Gemini key is not set: narration, transcription and the Gemini image engine can't be used yet.")
})

test("needsNode recognizes an install command that uses npm", () => {
  expect(needsNode("npm install -g @openai/codex")).toBe(true)
  expect(needsNode("npm i -g @openai/codex")).toBe(true)
  expect(needsNode("curl -fsSL https://claude.ai/install.sh | bash")).toBe(false)
  expect(needsNode("")).toBe(false)
})

test("commandLinkText names the error", () => {
  expect(commandLinkText("x is not a symlink")).toContain("x is not a symlink")
})

/** A fake GET /api/setup that answers from answers in turn; null means the server is down. */
function server(answers: ({ home: string; switching: boolean } | null)[]) {
  let i = 0
  const get = async () => {
    const a = answers[Math.min(i++, answers.length - 1)]
    if (!a) throw new Error("down")
    return a
  }
  return { get, polls: () => i }
}
const noSleep = async () => {}
const OLD = "/old"

test("waitForSwitch finishes when the server answers from the new folder", async () => {
  const s = server([{ home: OLD, switching: true }, null, { home: "/new", switching: false }])
  expect(await waitForSwitch(OLD, s.get, noSleep)).toBe("switched")
})

test("waitForSwitch fails when the old folder comes back after the server went down", async () => {
  const s = server([{ home: OLD, switching: true }, null, { home: OLD, switching: false }])
  expect(await waitForSwitch(OLD, s.get, noSleep)).toBe("failed")
  expect(s.polls()).toBe(3)
})

test("waitForSwitch fails when the old folder keeps answering with no switch pending", async () => {
  // The old server came back between two polls: never seen down.
  const s = server([{ home: OLD, switching: false }])
  expect(await waitForSwitch(OLD, s.get, noSleep, { failAfter: 5 })).toBe("failed")
  expect(s.polls()).toBe(5)
})

test("waitForSwitch waits while the switch is still pending", async () => {
  const s = server([{ home: OLD, switching: true }])
  expect(await waitForSwitch(OLD, s.get, noSleep, { tries: 20 })).toBe("timeout")
  expect(s.polls()).toBe(20)
})

test("the Git for Windows warning names Git Bash and the download link", () => {
  expect(GIT_BASH_TEXT).toContain("Git for Windows (Git Bash)")
  expect(GIT_BASH_TEXT).toContain("https://git-scm.com/downloads/win")
  expect(GIT_BASH_TEXT).toContain("Check again")
})
