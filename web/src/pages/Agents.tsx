import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import {
  deleteProfile,
  listAgents,
  listProfiles,
  restartSetup,
  type AgentInfo,
  type Profile,
} from "../api"
import ProfileForm from "../components/ProfileForm"
import { AgentAvatar } from "@/components/app/AgentAvatar"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { PersonIcon } from "@radix-ui/react-icons"
import { agentBadge } from "../statusMeta"
import { openSetup } from "../nav"
import { navigate } from "../router"

export default function Agents() {
  const [agents, setAgents] = useState<AgentInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [editing, setEditing] = useState<Profile | null>(null)

  const load = useCallback(async () => {
    try {
      const [a, p] = await Promise.all([listAgents(), listProfiles()])
      setAgents(a ?? [])
      setProfiles(p ?? [])
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  async function remove(id: string) {
    setError("")
    try {
      await deleteProfile(id)
      toast.success("Profile deleted.")
      await load()
    } catch (err) {
      setError((err as Error).message)
      toast.error((err as Error).message)
    }
  }

  async function rerunSetup() {
    try {
      await restartSetup()
      openSetup()
    } catch (err) {
      toast.error((err as Error).message)
    }
  }

  return (
    <div data-ui className="space-y-4">
      <PageHeader
        title="Agents"
        description="Installed agents and the profiles that combine an agent, model and arguments."
        actions={
          <Button variant="outline" onClick={rerunSetup}>
            Run setup again
          </Button>
        }
      />
      <div className="space-y-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        <Card>
          <CardHeader>
            <CardTitle>Installed agents</CardTitle>
            <CardDescription>CLI agents that profiles can use.</CardDescription>
          </CardHeader>
          <CardContent>
            {loading ? (
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                <Skeleton className="h-28" />
                <Skeleton className="h-28" />
              </div>
            ) : (
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {agents.map((a) => (
                  <div
                    key={a.id}
                    className={`min-w-0 space-y-2 rounded-lg border p-3${a.id === "gemini-bridge" ? " sm:col-span-2 lg:col-span-3" : ""}`}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <h3 className="text-sm font-semibold">{a.name}</h3>
                      {(() => {
                        const b = agentBadge(a)
                        return (
                          <Badge variant="outline" className={b.badge}>
                            {b.label}
                          </Badge>
                        )
                      })()}
                    </div>
                    {a.installed && a.path && <p className="break-all text-xs text-muted-foreground">{a.path}</p>}
                    {!a.installed && a.install && (
                      <pre className="overflow-auto rounded-md bg-muted/40 p-2 font-mono text-xs">{a.install}</pre>
                    )}
                    {a.note && <p className="text-xs text-muted-foreground">{a.note}</p>}
                    {a.homepage && (
                      <a
                        className="block break-all text-xs text-primary underline underline-offset-4"
                        href={a.homepage}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {a.homepage}
                      </a>
                    )}
                    {a.id === "gemini-bridge" && (
                        <Button size="sm" variant="outline" onClick={() => navigate({ page: "quota" })}>
                          Manage accounts and quota
                        </Button>
                      )}
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Profiles</CardTitle>
            <CardDescription>Ready-to-use combinations of agent, model and arguments.</CardDescription>
          </CardHeader>
          <CardContent>
            {loading ? (
              <Skeleton className="h-16 w-full" />
            ) : profiles.length === 0 ? (
              <EmptyState icon={PersonIcon} title="No profiles yet." />
            ) : (
              <ul className="divide-y rounded-md border">
                {profiles.map((p) => (
                  <li key={p.id} className="flex items-center justify-between gap-3 p-3">
                    <div className="flex min-w-0 items-center gap-3">
                      <AgentAvatar name={p.name} />
                      <div className="min-w-0 text-sm">
                        <div className="truncate font-medium">{p.name}</div>
                        <div className="truncate text-xs text-muted-foreground">
                          {p.agentId}
                          {p.model && ` · ${p.model}`}
                          {p.effort && ` · ${p.effort}`}
                          {p.extraArgs && p.extraArgs.length > 0 && ` · ${p.extraArgs.join(" ")}`}
                        </div>
                      </div>
                    </div>
                    <div className="flex shrink-0 gap-2">
                      <Button size="sm" variant="outline" onClick={() => setEditing(p)}>
                        Edit
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => remove(p.id)}>
                        Delete
                      </Button>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>New profile</CardTitle>
            <CardDescription>Create a new agent profile.</CardDescription>
          </CardHeader>
          <CardContent>
            <ProfileForm agents={agents} onSaved={load} />
          </CardContent>
        </Card>
      </div>

      <Dialog open={!!editing} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent data-ui>
          <DialogHeader>
            <DialogTitle>Edit profile</DialogTitle>
            <DialogDescription>Change this profile's name, model, effort or arguments.</DialogDescription>
          </DialogHeader>
          {editing && (
            <ProfileForm
              key={editing.id}
              agents={agents}
              initial={editing}
              onSaved={() => {
                setEditing(null)
                load()
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
