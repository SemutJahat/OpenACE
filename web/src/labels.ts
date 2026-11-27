export const KIND_LABEL: Record<string, string> = {
  character: "Character", location: "Location", object: "Object", style: "Style", logo: "Logo", audio: "Audio", voice: "Voice",
}
export const STATUS_LABEL: Record<string, string> = { draft: "Draft", active: "Active", archived: "Archived" }
export const kindLabel = (k: string) => KIND_LABEL[k] ?? k
export const statusLabel = (s: string) => STATUS_LABEL[s] ?? s
