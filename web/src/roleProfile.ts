import type { Profile, RoleInfo, Team } from "./api"

/**
 * The profile for role r in the production form: the owner's choice, then the
 * team default, then the role default, then the first profile. An empty string
 * means "not chosen" at every step, so it is skipped.
 */
export function roleProfile(
  roleId: string,
  chosen: Record<string, string>,
  team: Pick<Team, "roles"> | undefined,
  roleInfos: Pick<RoleInfo, "id" | "defaultProfileId">[],
  profiles: Pick<Profile, "id">[],
): string {
  const steps = [
    chosen[roleId],
    team?.roles?.[roleId],
    roleInfos.find((x) => x.id === roleId)?.defaultProfileId,
    profiles[0]?.id,
  ]
  return steps.find((v): v is string => typeof v === "string" && v !== "") ?? ""
}
