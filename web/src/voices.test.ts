import { describe, expect, test } from "vitest"
import type { TTSVoice } from "./api"
import { voiceGroups, voiceLabel } from "./voices"

const voices: TTSVoice[] = [
  { id: "gemini:Kore", name: "Kore", labels: { description: "Firm" }, provider: "gemini" },
  { id: "gemini:Puck", name: "Puck", labels: {}, provider: "gemini" },
  { id: "abc123", name: "Rachel", labels: {}, provider: "elevenlabs" },
]

describe("voiceGroups", () => {
  test("splits by provider, keeps order, labels Gemini with description", () => {
    const g = voiceGroups(voices)
    expect(g.gemini).toEqual([
      { value: "gemini:Kore", label: "Kore · Firm" },
      { value: "gemini:Puck", label: "Puck" },
    ])
    expect(g.elevenlabs).toEqual([{ value: "abc123", label: "Rachel" }])
  })
})

describe("voiceLabel", () => {
  test("listed gemini voice shows its label", () => {
    expect(voiceLabel("gemini:Kore", voices)).toBe("Kore · Firm")
  })
  test("unknown reference shows the raw string", () => {
    expect(voiceLabel("zzz999", voices)).toBe("zzz999")
  })
  test("empty is the default voice", () => {
    expect(voiceLabel("", voices)).toBe("")
    expect(voiceLabel("", voices, "(belum dipilih)")).toBe("(belum dipilih)")
  })
})
