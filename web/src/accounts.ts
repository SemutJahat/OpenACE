import type { CredentialRest } from "./api"

const USES: Record<string, string> = { image: "Images", tts: "Voice", stt: "Speech-to-text" }
const KINDS: Record<string, string> = { rate: "rate limit", quota: "quota" }

/** One status line for a rest, e.g. "Images: resting until 14:05 (rate limit)". */
export function restLine(r: CredentialRest, fmt: (iso: string) => string): string {
  const use = USES[r.use] ?? r.use
  if (r.kind === "refused") return `${use}: refused`
  return `${use}: resting until ${fmt(r.until)} (${KINDS[r.kind] ?? r.kind})`
}

/** ids with id moved one place up (-1) or down (1); unchanged at the ends. */
export function moveId(ids: string[], id: string, delta: -1 | 1): string[] {
  const i = ids.indexOf(id)
  const j = i + delta
  if (i < 0 || j < 0 || j >= ids.length) return ids
  const out = [...ids]
  ;[out[i], out[j]] = [out[j], out[i]]
  return out
}
