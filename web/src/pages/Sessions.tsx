import { useCallback, useEffect, useState } from "react"
import {
  createSession,
  killSession,
  listProfiles,
  listSessions,
  type Profile,
  type SessionInfo,
} from "../api"
import Terminal from "../components/Terminal"
import { useEvents } from "../useEvents"
import { toast } from "sonner"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { StatusBadge } from "@/components/app/StatusBadge"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { cn } from "@/lib/utils"
import { DesktopIcon } from "@radix-ui/react-icons"

export default function Sessions() {
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [sessions, setSessions] = useState<SessionInfo[]>([])
  const [selected, setSelected] = useState("")
  const [error, setError] = useState("")
  const [loading, setLoading] = useState(true)
  const [profileId, setProfileId] = useState("")
  const [dir, setDir] = useState("")
  const [prompt, setPrompt] = useState("")

  const load = useCallback(async () => {
    try {
      const [p, s] = await Promise.all([listProfiles(), listSessions()])
      setProfiles(p ?? [])
      setSessions(s ?? [])
      setProfileId((cur) => cur || (p?.[0]?.id ?? ""))
      setError("")
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load() // initial load, so the page is not empty if the WS fails to connect
  }, [load])

  useEvents(
    (m) => {
      if (m.type !== "session") return
      const s = m.data
      setSessions((cur) => {
        const i = cur.findIndex((x) => x.id === s.id)
        if (i < 0) return [s, ...cur]
        const next = cur.slice()
        next[i] = s
        return next
      })
    },
    load, // reloaded once the WS opens: closes the snapshot gap
  )

  async function start(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      const s = await createSession({
        profileId,
        dir: dir || undefined,
        prompt: prompt || undefined,
      })
      setSessions((cur) => (cur.some((x) => x.id === s.id) ? cur : [s, ...cur]))
      setSelected(s.id)
      setPrompt("")
      toast.success("Session started.")
    } catch (err) {
      setError((err as Error).message)
      toast.error((err as Error).message)
    }
  }

  async function kill(id: string) {
    setError("")
    try {
      await killSession(id)
      toast.success("Session stopped.")
    } catch (err) {
      setError((err as Error).message)
      toast.error((err as Error).message)
    }
  }

  const profileName = (id: string) => profiles.find((p) => p.id === id)?.name ?? id

  return (
    <div data-ui className="flex flex-col lg:h-full lg:min-h-0">
      <PageHeader title="Sessions" description="Run agents in a terminal and keep an eye on running sessions." />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <div className="grid gap-4 lg:min-h-0 lg:flex-1 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <div className="min-w-0 space-y-4 lg:min-h-0 lg:overflow-y-auto">
          <Card>
            <CardHeader>
              <CardTitle>Start a session</CardTitle>
              <CardDescription>Pick a profile, then add a folder and prompt if you need to.</CardDescription>
            </CardHeader>
            <CardContent>
              <form className="grid gap-4" onSubmit={start}>
                <div className="grid gap-2">
                  <Label htmlFor="sess-profile">Profile</Label>
                  <Select value={profileId} onValueChange={setProfileId} required>
                    <SelectTrigger id="sess-profile" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {profiles.map((p) => (
                        <SelectItem key={p.id} value={p.id}>
                          {p.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="sess-dir">Folder (optional)</Label>
                  <Input id="sess-dir" value={dir} onChange={(e) => setDir(e.target.value)} />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="sess-prompt">Prompt (optional)</Label>
                  <Textarea id="sess-prompt" value={prompt} onChange={(e) => setPrompt(e.target.value)} rows={3} />
                </div>
                <div>
                  <Button type="submit" disabled={!profileId}>
                    Start
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>

          {loading ? (
            <Skeleton className="h-32 w-full" />
          ) : sessions.length === 0 ? (
            <EmptyState icon={DesktopIcon} title="No sessions yet." />
          ) : (
            <Card className="py-0">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Status</TableHead>
                    <TableHead>Profile</TableHead>
                    <TableHead>Folder</TableHead>
                    <TableHead className="w-0" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {sessions.map((s) => (
                    <TableRow
                      key={s.id}
                      tabIndex={0}
                      aria-selected={s.id === selected}
                      data-state={s.id === selected ? "selected" : undefined}
                      className={cn("cursor-pointer", s.id === selected && "bg-muted")}
                      onClick={() => setSelected(s.id)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault()
                          setSelected(s.id)
                        }
                      }}
                    >
                      <TableCell>
                        <StatusBadge kind="session" status={s.state} />
                      </TableCell>
                      <TableCell className="font-medium">{profileName(s.profileId)}</TableCell>
                      <TableCell className="max-w-48 truncate text-muted-foreground" title={s.dir}>
                        {s.dir}
                      </TableCell>
                      <TableCell className="text-right">
                        {s.state !== "exited" && (
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={(e) => {
                              e.stopPropagation()
                              kill(s.id)
                            }}
                          >
                            Stop
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </Card>
          )}
        </div>
        {/* The terminal fills this cell: the page chains h-full from <main> on lg; below lg the cell gets its own height. */}
        <div className="flex h-[60vh] min-h-0 min-w-0 flex-col lg:h-auto">
          {selected ? (
            <Terminal key={selected} sessionId={selected} />
          ) : (
            <EmptyState icon={DesktopIcon} title="Choose a session to open its terminal." />
          )}
        </div>
      </div>
    </div>
  )
}
