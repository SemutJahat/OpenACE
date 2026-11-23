import type { Profile, RoleInfo, Team } from "./api"

/**
 * Profil awal per peran di tim: profil tim, lalu default peran, dipakai hanya
 * bila profilnya masih ada; selain itu string kosong (pemilik harus memilih).
 */
export function rolePrefill(team: Team, roles: RoleInfo[], profiles: Pick<Profile, "id">[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const r of new Set((team.stages ?? []).map((s) => s.role))) {
    const want = team.roles?.[r] || roles.find((x) => x.id === r)?.defaultProfileId || ""
    out[r] = profiles.some((p) => p.id === want) ? want : ""
  }
  return out
}
