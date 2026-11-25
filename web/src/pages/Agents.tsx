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
import ClonerPrereqs from "../components/ClonerPrereqs"
import RemotionSetup from "../components/RemotionSetup"
import { Credentials, ImageEngines, Voice } from "../components/ToolSettings"
import YouTubeSettings from "../components/YouTubeSettings"
import { AgentAvatar } from "@/components/app/AgentAvatar"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { PersonIcon } from "@radix-ui/react-icons"
import { readyBadge } from "../statusMeta"
import { openSetup } from "../nav"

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
      toast.success("Profil dihapus.")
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
    <div data-ui className="space-y-6">
      <PageHeader
        title="Agent"
        description="Agent terpasang, profil, kunci layanan, dan alat pendukung produksi."
        actions={
          <Button variant="outline" onClick={rerunSetup}>
            Jalankan setup lagi
          </Button>
        }
      />
      {/* forceMount keeps every tab mounted, so install polling, unsaved edits and the
          YouTube auth link survive a tab switch. */}
      <Tabs defaultValue="profil">
        <TabsList className="flex-wrap">
          <TabsTrigger value="profil">Profil</TabsTrigger>
          <TabsTrigger value="kunci">Kunci layanan</TabsTrigger>
          <TabsTrigger value="gambar">Mesin gambar</TabsTrigger>
          <TabsTrigger value="suara">Suara</TabsTrigger>
          <TabsTrigger value="remotion">Remotion</TabsTrigger>
          <TabsTrigger value="cloner">Unduh video</TabsTrigger>
          <TabsTrigger value="youtube">YouTube</TabsTrigger>
        </TabsList>

        <TabsContent value="profil" forceMount className="space-y-6 data-[state=inactive]:hidden">
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <Card>
            <CardHeader>
              <CardTitle>Agent terpasang</CardTitle>
              <CardDescription>Agent CLI yang bisa dipakai oleh profil dan sesi.</CardDescription>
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
                    <div key={a.id} className="space-y-2 rounded-lg border p-4">
                      <div className="flex items-center justify-between gap-2">
                        <h3 className="text-sm font-semibold">{a.name}</h3>
                        {a.installed ? (
                          <Badge variant="outline" className={readyBadge(true)}>
                            Terpasang · v{a.version}
                          </Badge>
                        ) : (
                          <Badge variant="outline" className={readyBadge(false)}>
                            Belum terpasang
                          </Badge>
                        )}
                      </div>
                      {a.installed && a.path && <p className="break-all text-xs text-muted-foreground">{a.path}</p>}
                      {!a.installed && a.install && (
                        <pre className="overflow-auto rounded-md bg-muted/40 p-2 font-mono text-xs">{a.install}</pre>
                      )}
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
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Profil</CardTitle>
              <CardDescription>Kombinasi agent, model, dan argumen yang siap dipakai.</CardDescription>
            </CardHeader>
            <CardContent>
              {loading ? (
                <Skeleton className="h-16 w-full" />
              ) : profiles.length === 0 ? (
                <EmptyState icon={PersonIcon} title="Belum ada profil." />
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
                          Ubah
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => remove(p.id)}>
                          Hapus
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
              <CardTitle>Profil baru</CardTitle>
              <CardDescription>Buat profil agent baru.</CardDescription>
            </CardHeader>
            <CardContent>
              <ProfileForm agents={agents} onSaved={load} />
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="kunci" forceMount className="data-[state=inactive]:hidden">
          <Credentials />
        </TabsContent>
        <TabsContent value="gambar" forceMount className="data-[state=inactive]:hidden">
          <ImageEngines />
        </TabsContent>
        <TabsContent value="suara" forceMount className="data-[state=inactive]:hidden">
          <Voice />
        </TabsContent>
        <TabsContent value="remotion" forceMount className="data-[state=inactive]:hidden">
          <RemotionSetup />
        </TabsContent>
        <TabsContent value="cloner" forceMount className="data-[state=inactive]:hidden">
          <ClonerPrereqs />
        </TabsContent>
        <TabsContent value="youtube" forceMount className="data-[state=inactive]:hidden">
          <YouTubeSettings />
        </TabsContent>
      </Tabs>

      <Dialog open={!!editing} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent data-ui>
          <DialogHeader>
            <DialogTitle>Ubah profil</DialogTitle>
            <DialogDescription>Ubah nama, model, effort, atau argumen profil ini.</DialogDescription>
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
