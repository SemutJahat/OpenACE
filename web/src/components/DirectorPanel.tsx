import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { ExclamationTriangleIcon, PaperPlaneIcon, PlayIcon, ReaderIcon, StopIcon } from "@radix-ui/react-icons"
import {
  getDirector,
  sendDirectorMessage,
  startDirector,
  stopDirector,
  type ChatMessage,
  type DirectorInfo,
  type Profile,
} from "../api"
import { showDirectorChat } from "../board"
import { useEvents } from "../useEvents"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { cn } from "@/lib/utils"
import Terminal from "./Terminal"
import { isInsideTerminal } from "../sheetGuards"

const MAX_MESSAGE = 8192

const STATE_BADGE: Record<string, { label: string; className: string }> = {
  running: { label: "Berjalan", className: "border-blue-500/30 bg-blue-500/15 text-blue-300" },
  ended: { label: "Berhenti", className: "border-zinc-500/30 bg-zinc-500/15 text-zinc-300" },
}

function ProfileSelect({ profiles, value, onChange }: { profiles: Profile[]; value: string; onChange: (v: string) => void }) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger size="sm" className="min-w-0 flex-1" aria-label="Profil Director">
        <SelectValue placeholder="Pilih profil" />
      </SelectTrigger>
      <SelectContent>
        {profiles.map((p) => (
          <SelectItem key={p.id} value={p.id}>
            {p.name} ({p.model || "default"})
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

export default function DirectorPanel({
  productionId,
  profiles,
  onClose,
  open = true,
}: {
  productionId: string
  profiles: Profile[]
  onClose: () => void
  /** The Sheet is shown; false lets it slide out before the parent unmounts it. */
  open?: boolean
}) {
  const [info, setInfo] = useState<DirectorInfo | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [error, setError] = useState("")
  const [profileId, setProfileId] = useState("")
  const [text, setText] = useState("")
  const [term, setTerm] = useState(false)
  const [busy, setBusy] = useState(false)
  const end = useRef<HTMLDivElement>(null)

  const load = useCallback(async () => {
    try {
      const d = await getDirector(productionId)
      setInfo(d)
      setMessages(d.messages ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [productionId])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    if (!profileId && profiles.length > 0) setProfileId(profiles[0].id)
  }, [profiles, profileId])

  // setelah berhenti, tawarkan profil Director sebelumnya
  const prevProfile = info?.profileId
  useEffect(() => {
    if (prevProfile && profiles.some((p) => p.id === prevProfile)) setProfileId(prevProfile)
  }, [prevProfile, profiles])

  useEvents((m) => {
    if (m.type === "chat" && m.data.productionId === productionId) {
      setMessages((cur) => (cur.some((x) => String(x.id) === String(m.data.id)) ? cur : [...cur, m.data]))
    } else if (m.type === "director" && m.data.productionId === productionId) {
      const d = m.data
      setInfo((cur) => ({
        messages: cur?.messages ?? null,
        state: d.state,
        sessionId: d.sessionId,
        profileId: d.profileId,
        startedAt: d.startedAt,
      }))
    }
  }, load)

  useEffect(() => {
    end.current?.scrollIntoView?.({ block: "end" })
  }, [messages.length])

  /** Runs an action; failure always shows a toast, success shows `ok` when given. */
  const act = async (fn: () => Promise<unknown>, ok?: string) => {
    setBusy(true)
    try {
      await fn()
      if (ok) toast.success(ok)
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const start = () =>
    act(async () => {
      setInfo(await startDirector(productionId, profileId))
      setTerm(false)
      await load()
    }, "Director dimulai")

  const state = info?.state ?? "none"
  const badge = STATE_BADGE[state]
  const chat = info && showDirectorChat(state, messages.length) && (
    <div className="flex min-h-40 flex-1 flex-col gap-2 overflow-y-auto rounded-lg border bg-muted/20 p-3">
      {messages.map((m) => (
        <div
          key={m.id}
          data-author={m.author}
          className={cn(
            "max-w-[85%] rounded-lg px-3 py-2 text-sm whitespace-pre-wrap",
            m.author === "owner" && "self-end bg-primary text-primary-foreground",
            m.author === "director" && "self-start border bg-card",
            m.author === "system" && "max-w-full self-stretch border border-dashed text-xs text-muted-foreground",
          )}
        >
          {m.text}
        </div>
      ))}
      {messages.length === 0 && <p className="m-auto text-sm text-muted-foreground">Belum ada pesan.</p>}
      <div ref={end} />
    </div>
  )

  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        data-ui
        className="w-full gap-0 p-0 sm:max-w-[560px]"
        onEscapeKeyDown={(e) => {
          if (isInsideTerminal(e.target)) e.preventDefault()
        }}
      >
        <SheetHeader className="border-b p-4 pr-12">
          <div className="flex items-center gap-2">
            <SheetTitle className="text-lg">Director</SheetTitle>
            {badge && (
              <Badge variant="outline" className={badge.className}>
                {badge.label}
              </Badge>
            )}
          </div>
          <SheetDescription>Obrolan dengan Director produksi ini.</SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
          {error && (
            <Alert variant="destructive">
              <ExclamationTriangleIcon />
              <AlertTitle>Gagal memuat Director</AlertTitle>
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          {!info && !error && (
            <div className="flex flex-col gap-2" aria-busy="true" aria-label="Memuat Director">
              <Skeleton className="h-10 w-3/4" />
              <Skeleton className="ml-auto h-10 w-2/3" />
              <Skeleton className="h-10 w-1/2" />
            </div>
          )}

          {state === "none" && chat}
          {info && state === "none" && (
            <div className="flex flex-col gap-3 rounded-lg border p-3">
              <p className="text-sm text-muted-foreground">Director adalah agent yang memantau produksi ini dan bisa kamu ajak bicara.</p>
              <div className="flex items-center gap-2">
                <ProfileSelect profiles={profiles} value={profileId} onChange={setProfileId} />
                <Button size="sm" disabled={!profileId || busy} onClick={start}>
                  <PlayIcon />
                  Mulai Director
                </Button>
              </div>
            </div>
          )}

          {info && state !== "none" && (
            <>
              {state === "ended" && (
                <Alert>
                  <StopIcon />
                  <AlertTitle>Director berhenti</AlertTitle>
                  <AlertDescription>
                    <div className="mt-1 flex w-full items-center gap-2">
                      <ProfileSelect profiles={profiles} value={profileId} onChange={setProfileId} />
                      <Button size="sm" disabled={!profileId || busy} onClick={start}>
                        <PlayIcon />
                        Mulai lagi
                      </Button>
                    </div>
                  </AlertDescription>
                </Alert>
              )}
              {chat}
              {state === "running" && (
                <>
                  <form
                    className="flex flex-col gap-2"
                    onSubmit={(e) => {
                      e.preventDefault()
                      const t = text.trim()
                      if (!t) return
                      act(async () => {
                        await sendDirectorMessage(productionId, t)
                        setText("")
                      }) // no success toast: the message shows up in the chat
                    }}
                  >
                    <Textarea
                      value={text}
                      onChange={(e) => setText(e.target.value)}
                      rows={2}
                      maxLength={MAX_MESSAGE}
                      placeholder="Pesan untuk Director"
                      aria-label="Pesan untuk Director"
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) e.currentTarget.form?.requestSubmit()
                      }}
                    />
                    <div className="flex flex-wrap items-center gap-2">
                      <Button type="button" size="sm" variant="ghost" onClick={() => setTerm((v) => !v)}>
                        <ReaderIcon />
                        {term ? "Sembunyikan terminal" : "Lihat terminal"}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="text-destructive hover:text-destructive"
                        disabled={busy}
                        onClick={() =>
                          act(async () => {
                            await stopDirector(productionId)
                            await load()
                          }, "Director dihentikan")
                        }
                      >
                        <StopIcon />
                        Hentikan Director
                      </Button>
                      <Button type="submit" size="sm" className="ml-auto" disabled={!text.trim() || busy}>
                        <PaperPlaneIcon />
                        Kirim
                      </Button>
                    </div>
                  </form>
                  {term && info.sessionId && (
                    <div className="flex h-72 shrink-0 flex-col">
                      <Terminal key={info.sessionId} sessionId={info.sessionId} />
                    </div>
                  )}
                </>
              )}
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
