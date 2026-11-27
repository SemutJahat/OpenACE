import { describe, expect, test } from "vitest"
import type { TTSVoice } from "./api"
import { voiceGroups, voiceLabel } from "./voices"

const voices: TTSVoice[] = [
  { id: "gemini:Kore", name: "Kore", labels: { description: "Firm" }, provider: "gemini" },
  { id: "gemini:Puck", name: "Puck", labels: {}, provider: "gemini" },
]
// An old server could still answer with an ElevenLabs voice.
const withOld = [...voices, { id: "abc123", name: "Rachel", labels: {}, provider: "elevenlabs" } as unknown as TTSVoice]

describe("voiceGroups", () => {
  test("lists Gemini voices in order, labelled with their description", () => {
    expect(voiceGroups(voices)).toEqual({
      gemini: [
        { value: "gemini:Kore", label: "Kore · Firm" },
        { value: "gemini:Puck", label: "Puck" },
      ],
    })
  })
  test("ignores anything that is not a Gemini voice", () => {
    expect(voiceGroups(withOld)).toEqual(voiceGroups(voices))
  })
})

describe("voiceLabel", () => {
  test("listed gemini voice shows its label", () => {
    expect(voiceLabel("gemini:Kore", voices)).toBe("Kore · Firm")
  })
  test("unknown or old ElevenLabs reference shows the raw string", () => {
    expect(voiceLabel("zzz999", voices)).toBe("zzz999")
    expect(voiceLabel("abc123", withOld)).toBe("abc123")
  })
  test("empty is the default voice", () => {
    expect(voiceLabel("", voices)).toBe("")
    expect(voiceLabel("", voices, "(not chosen)")).toBe("(not chosen)")
  })
})
