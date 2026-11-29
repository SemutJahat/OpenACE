import type { SocialAccount, SocialPlatform } from "./api"

export const PLATFORMS: { id: SocialPlatform; label: string }[] = [
  { id: "youtube", label: "YouTube" },
  { id: "instagram", label: "Instagram" },
  { id: "facebook", label: "Facebook" },
  { id: "tiktok", label: "TikTok" },
]

/** The channel an upload picks when the owner chooses none. It mirrors the server's pickYouTubeAccount
 * default: the one connected YouTube account of the production's brand, else "" (the owner must choose). */
export function defaultChannel(accts: SocialAccount[], personaId: string | undefined): string {
  if (!personaId) return ""
  const mine = accts.filter((a) => a.platform === "youtube" && a.connected && a.personaId === personaId)
  return mine.length === 1 ? mine[0].id : ""
}

/** Accounts by platform, in the given order; all four keys are always present. */
export function groupByPlatform(accts: SocialAccount[]): Record<SocialPlatform, SocialAccount[]> {
  const out: Record<SocialPlatform, SocialAccount[]> = { youtube: [], instagram: [], facebook: [], tiktok: [] }
  for (const a of accts) out[a.platform]?.push(a)
  return out
}
