import type { Profile, RoleInfo, Team } from "./api"

/**
 * Profil untuk peran r di form produksi: pilihan pemilik, lalu default team,
 * lalu default peran, lalu profil pertama. String kosong berarti "belum
 * dipilih" di setiap langkah, jadi dilewati.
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
