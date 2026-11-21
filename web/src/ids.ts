export function slug(s: string): string {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "")
}

/** Id untuk entri baru: tolak id kosong dan id yang sudah ada (termasuk bawaan). */
export function newId(name: string, existing: string[], useSlug = true): { id?: string; error?: string } {
  const id = useSlug ? slug(name) : name.trim()
  if (!id) return { error: "Nama harus berisi huruf atau angka supaya bisa dijadikan id." }
  if (existing.includes(id)) return { error: `Id "${id}" sudah ada. Pilih nama lain.` }
  return { id }
}
