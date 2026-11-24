import type { RoleInfo } from "./api"

// showImageEngine reports whether the team editor shows the "Mesin gambar"
// field for a role: only roles that make images, or any role that already
// has an engine stored (so a saved choice never disappears unseen).
export function showImageEngine(role: RoleInfo | undefined, stored: string | undefined): boolean {
  if (stored) return true
  return role?.usesImages === true
}
