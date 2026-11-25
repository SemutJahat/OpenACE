import { expect, test } from "vitest"
import { STEPS, canContinue, firstOpenStep, needsNode, reminderText, type SetupStatus, type StepState } from "./setup"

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
  }
}

test("firstOpenStep lompat ke langkah pertama yang belum siap", () => {
  expect(firstOpenStep(status({}))).toBe(0)
  expect(firstOpenStep(status({ data: "ready" }))).toBe(1)
  expect(firstOpenStep(status({ data: "ready", agent: "ready", profile: "ready", keys: "skipped" }))).toBe(3)
  expect(
    firstOpenStep(status({ data: "ready", agent: "ready", profile: "ready", keys: "ready", render: "ready" })),
  ).toBe(5)
})

test("canContinue mewajibkan data, agent, profil", () => {
  const s = status({ data: "ready", agent: "ready" })
  expect(canContinue("data", s)).toBe(true)
  expect(canContinue("agent", s)).toBe(true)
  expect(canContinue("profile", s)).toBe(false)
  expect(canContinue("profile", status({ profile: "skipped" }))).toBe(false)
  expect(canContinue("keys", s)).toBe(true)
  expect(canContinue("render", s)).toBe(true)
})

test("reminderText punya teks untuk setiap langkah", () => {
  expect(STEPS.every((s) => reminderText(s).length > 0)).toBe(true)
  expect(reminderText("keys")).toBe("Kunci Gemini belum diisi: suara Gemini dan mesin gambar Gemini belum bisa dipakai.")
})

test("needsNode mengenali perintah pasang lewat npm", () => {
  expect(needsNode("npm install -g @openai/codex")).toBe(true)
  expect(needsNode("npm i -g opencode-ai")).toBe(true)
  expect(needsNode("curl -fsSL https://claude.ai/install.sh | bash")).toBe(false)
  expect(needsNode("")).toBe(false)
})
