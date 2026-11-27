import { useEffect, useState } from "react"
import { toast } from "sonner"
import { listPlans, listProfiles, listRoles, listTeams, type Profile, type RoleInfo, type Team } from "../../api"
import { rolePrefill } from "../../rolePrefill"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

export const TEAM_ID = "judul-ke-video"

/**
 * Loads the roles of the title-to-video team with a profile per role while `open`.
 * The profile of the plan `planId` wins when it still exists; otherwise the team and role defaults apply.
 */
export function useTitleVideoRoles(open: boolean, planId?: string) {
  const [team, setTeam] = useState<Team | null>(null)
  const [roleInfos, setRoleInfos] = useState<RoleInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [roles, setRoles] = useState<Record<string, string>>({})

  useEffect(() => {
    if (!open) return
    let live = true
    Promise.all([listTeams(), listRoles(), listProfiles(), planId ? listPlans() : Promise.resolve(null)])
      .then(([t, r, p, plans]) => {
        if (!live) return
        const tm = (t ?? []).find((x) => x.id === TEAM_ID) ?? null
        const ri = r ?? []
        const pr = p ?? []
        const stored = plans?.find((x) => x.id === planId)?.roles ?? {}
        const next = tm ? rolePrefill(tm, ri, pr) : {}
        for (const id of Object.keys(next)) if (pr.some((x) => x.id === stored[id])) next[id] = stored[id]
        setTeam(tm)
        setRoleInfos(ri)
        setProfiles(pr)
        setRoles(next)
        if (!tm) toast.error("The title-to-video team was not found")
      })
      .catch((e) => live && toast.error((e as Error).message))
    return () => {
      live = false
    }
  }, [open, planId])

  return { team, roleInfos, profiles, roles, setRoles }
}

/** One profile Select per role. */
export function RoleSelects({
  roles,
  roleInfos,
  profiles,
  onChange,
}: {
  roles: Record<string, string>
  roleInfos: RoleInfo[]
  profiles: Profile[]
  onChange: (role: string, profileId: string) => void
}) {
  return (
    <>
      {Object.keys(roles).map((r) => {
        const label = `Profile for the ${roleInfos.find((x) => x.id === r)?.name ?? r} role`
        return (
          <div key={r} className="grid gap-2">
            <Label>{label}</Label>
            <Select value={roles[r]} onValueChange={(v) => onChange(r, v)}>
              <SelectTrigger className="w-full" aria-label={label}>
                <SelectValue placeholder="Choose a profile" />
              </SelectTrigger>
              <SelectContent>
                {profiles.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name} ({p.model || "default"})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )
      })}
      {profiles.length === 0 && <p className="text-sm text-muted-foreground">Create a profile on the Agents page first.</p>}
    </>
  )
}
