export interface FlowStage {
  id: string
  role: string
  after: string[] | null
  /** Pola output tahap; kalau diisi menggantikan output peran. */
  outputs?: string[] | null
}

/** Merapikan id dan daftar tunggu tahap sebelum disimpan; kolom lain (mis. outputs) ikut terbawa. */
export function cleanStages<T extends FlowStage>(stages: T[]): T[] {
  return stages.map((s) => ({ ...s, id: s.id.trim(), after: (s.after ?? []).map((a) => a.trim()) }))
}

/** Memvalidasi alur team di klien. Mengembalikan pesan kesalahan, atau null kalau sah. */
export function validateFlow(raw: FlowStage[]): string | null {
  const stages = raw.map((s) => ({ ...s, id: s.id.trim(), after: (s.after ?? []).map((a) => a.trim()) }))
  if (stages.length === 0) return "Alur harus punya minimal satu tahap."
  const ids = new Set<string>()
  for (const s of stages) {
    const id = s.id
    if (!id) return "Setiap tahap harus punya id."
    if (!s.role.trim()) return `Tahap "${id}" belum punya peran.`
    if (ids.has(id)) return `Id tahap ganda: "${id}".`
    ids.add(id)
  }
  for (const s of stages) {
    for (const a of s.after) {
      if (!ids.has(a)) return `Tahap "${s.id}" menunggu tahap yang tidak dikenal: "${a}".`
    }
  }
  // deteksi siklus (Kahn)
  const indeg = new Map<string, number>()
  for (const s of stages) indeg.set(s.id, new Set(s.after).size)
  const queue = stages.filter((s) => indeg.get(s.id) === 0).map((s) => s.id)
  let seen = 0
  while (queue.length) {
    const cur = queue.shift()!
    seen++
    for (const s of stages) {
      if ((s.after).includes(cur)) {
        const n = (indeg.get(s.id) ?? 0) - 1
        indeg.set(s.id, n)
        if (n === 0) queue.push(s.id)
      }
    }
  }
  if (seen !== stages.length) return "Alur mengandung siklus: tahap saling menunggu."
  return null
}

/**
 * Toggles stage `id` in a stage's `after` list. The result keeps only ids of known
 * stages, once each, so a stale or empty id (e.g. after a rename) is dropped.
 */
export function toggleAfter(after: string[] | null, id: string, knownIds: Iterable<string>): string[] {
  const known = new Set(knownIds)
  const list = after ?? []
  const keep = [...new Set(list)].filter((a) => a !== id && known.has(a))
  return list.includes(id) ? keep : [...keep, id]
}

/** Ids in `after` that match no known stage (each once), to show them as removable. */
export function unknownAfter(after: string[] | null, knownIds: Iterable<string>): string[] {
  const known = new Set(knownIds)
  return [...new Set((after ?? []).filter((a) => !known.has(a)))]
}
