import type { TTSVoice } from "./api"

export interface VoiceOption {
  value: string
  label: string
}

// voiceGroups lists the Gemini voices; anything else is ignored.
export function voiceGroups(voices: TTSVoice[]): { gemini: VoiceOption[] } {
  const gemini: VoiceOption[] = []
  for (const v of voices) {
    if (v.provider !== "gemini") continue
    const d = v.labels?.description
    gemini.push({ value: v.id, label: d ? `${v.name} · ${d}` : v.name })
  }
  return { gemini }
}

// emptyLabel is what an empty reference reads as ("" leaves the placeholder).
export function voiceLabel(ref: string, voices: TTSVoice[], emptyLabel = ""): string {
  if (!ref) return emptyLabel
  const hit = voiceGroups(voices).gemini.find((o) => o.value === ref)
  return hit ? hit.label : ref
}
