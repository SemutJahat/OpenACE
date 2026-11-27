import type { Profile, RoleInfo, Team } from "./api"

/**
 * The starting profile per role in a team: the team's profile, then the role's
 * default, used only when that profile still exists; otherwise an empty string
 * (the owner must choose).
 */
export function rolePrefill(team: Team, roles: RoleInfo[], profiles: Pick<Profile, "id">[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const r of new Set((team.stages ?? []).map((s) => s.role))) {
    const want = team.roles?.[r] || roles.find((x) => x.id === r)?.defaultProfileId || ""
    out[r] = profiles.some((p) => p.id === want) ? want : ""
  }
  return out
}
