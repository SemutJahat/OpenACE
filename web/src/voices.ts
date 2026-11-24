import type { TTSVoice } from "./api"

export interface VoiceOption {
  value: string
  label: string
}

export function voiceGroups(voices: TTSVoice[]): { gemini: VoiceOption[]; elevenlabs: VoiceOption[] } {
  const gemini: VoiceOption[] = []
  const elevenlabs: VoiceOption[] = []
  for (const v of voices) {
    if (v.provider === "gemini") {
      const d = v.labels?.description
      gemini.push({ value: v.id, label: d ? `${v.name} · ${d}` : v.name })
    } else {
      elevenlabs.push({ value: v.id, label: v.name })
    }
  }
  return { gemini, elevenlabs }
}

// emptyLabel is what an empty reference reads as ("" leaves the placeholder).
export function voiceLabel(ref: string, voices: TTSVoice[], emptyLabel = ""): string {
  if (!ref) return emptyLabel
  const g = voiceGroups(voices)
  const hit = [...g.gemini, ...g.elevenlabs].find((o) => o.value === ref)
  return hit ? hit.label : ref
}
