export function slug(s: string): string {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "")
}

/** Id for a new entry: rejects an empty id and one that already exists (built-ins included). */
export function newId(name: string, existing: string[], useSlug = true): { id?: string; error?: string } {
  const id = useSlug ? slug(name) : name.trim()
  if (!id) return { error: "The name needs letters or numbers so it can become an id." }
  if (existing.includes(id)) return { error: `The id "${id}" already exists. Pick another name.` }
  return { id }
}
