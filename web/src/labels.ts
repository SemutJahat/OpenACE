export const KIND_LABEL: Record<string, string> = {
  character: "Karakter", location: "Lokasi", object: "Objek", style: "Gaya", logo: "Logo", audio: "Audio", voice: "Suara",
}
export const STATUS_LABEL: Record<string, string> = { draft: "Draf", active: "Aktif", archived: "Diarsipkan" }
export const kindLabel = (k: string) => KIND_LABEL[k] ?? k
export const statusLabel = (s: string) => STATUS_LABEL[s] ?? s
