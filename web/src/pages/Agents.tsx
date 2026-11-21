import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import {
  createProfile,
  deleteProfile,
  listAgents,
  listProfiles,
  type AgentInfo,
  type Profile,
} from "../api"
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
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { PersonIcon } from "@radix-ui/react-icons"

export default function Agents() {
  const [agents, setAgents] = useState<AgentInfo[]>([])
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [name, setName] = useState("")
  const [agentId, setAgentId] = useState("")
  const [model, setModel] = useState("")
  const [effort, setEffort] = useState("")
  const [extra, setExtra] = useState("")

  const load = useCallback(async () => {
    try {
      const [a, p] = await Promise.all([listAgents(), listProfiles()])
      setAgents(a ?? [])
      setProfiles(p ?? [])
      setAgentId((cur) => cur || (a?.[0]?.id ?? ""))
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      await createProfile({
        name,
        agentId,
        model,
        effort,
        extraArgs: extra.split(/\s+/).filter(Boolean),
      })
      toast.success(`Profil ${name} disimpan.`)
      setName("")
      setModel("")
      setEffort("")
      setExtra("")
      await load()
    } catch (err) {
      setError((err as Error).message)
      toast.error((err as Error).message)
    }
  }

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

  return (
    <div data-ui className="space-y-6">
      <PageHeader title="Agent" description="Agent terpasang, profil, kunci layanan, dan alat pendukung produksi." />
      {/* forceMount keeps every tab mounted, so install polling, unsaved edits and the
          YouTube auth link survive a tab switch. */}
      <Tabs defaultValue="profil">
        <TabsList className="flex-wrap">
          <TabsTrigger value="profil">Profil</TabsTrigger>
          <TabsTrigger value="kunci">Kunci layanan</TabsTrigger>
          <TabsTrigger value="gambar">Mesin gambar</TabsTrigger>
          <TabsTrigger value="suara">Suara</TabsTrigger>
          <TabsTrigger value="remotion">Remotion</TabsTrigger>
          <TabsTrigger value="cloner">Cloner</TabsTrigger>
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
                          <Badge variant="outline" className="border-emerald-500/30 bg-emerald-500/15 text-emerald-300">
                            Terpasang · v{a.version}
                          </Badge>
                        ) : (
                          <Badge variant="outline" className="border-amber-500/30 bg-amber-500/15 text-amber-300">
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
                      <Button size="sm" variant="outline" onClick={() => remove(p.id)}>
                        Hapus
                      </Button>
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
              <form className="grid max-w-md gap-4" onSubmit={submit}>
                <div className="grid gap-2">
                  <Label htmlFor="prof-name">Nama</Label>
                  <Input id="prof-name" value={name} onChange={(e) => setName(e.target.value)} required />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="prof-agent">Agent</Label>
                  <Select value={agentId} onValueChange={setAgentId} required>
                    <SelectTrigger id="prof-agent" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {agents.map((a) => (
                        <SelectItem key={a.id} value={a.id}>
                          {a.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="prof-model">Model</Label>
                  <Input id="prof-model" value={model} onChange={(e) => setModel(e.target.value)} />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="prof-effort">Effort</Label>
                  <Input id="prof-effort" value={effort} onChange={(e) => setEffort(e.target.value)} />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="prof-extra">Argumen tambahan</Label>
                  <Input id="prof-extra" value={extra} onChange={(e) => setExtra(e.target.value)} placeholder="--debug --foo" />
                </div>
                <div>
                  <Button type="submit" disabled={!agentId}>
                    Simpan profil
                  </Button>
                </div>
              </form>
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
    </div>
  )
}
