import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { CheckIcon, CopyIcon } from "@radix-ui/react-icons"
import {
  finishSetup,
  getPrereqs,
  getSetup,
  installNode,
  killSession,
  listAgents,
  listCredentials,
  listProfiles,
  pickHome,
  refreshPath,
  saveCredential,
  setDefaultProfile,
  setupStep,
  signinAgent,
  switchHome,
  type AgentInfo,
  type CredentialStatus,
  type NodeStatus,
  type Profile,
} from "../api"
import { openNewProduction } from "../nav"
import {
  STEPS,
  canContinue,
  firstOpenStep,
  needsNode,
  reminderText,
  type SetupStatus,
  type SetupStep,
  type StepState,
} from "../setup"
import ClonerPrereqs from "../components/ClonerPrereqs"
import ProfileForm from "../components/ProfileForm"
import RemotionSetup from "../components/RemotionSetup"
import Terminal from "../components/Terminal"
import { AgentAvatar } from "@/components/app/AgentAvatar"
import { Logo } from "@/components/app/Logo"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import { prereqLabel } from "../board"
import { readyBadge, TONE_BADGE, TONE_TEXT } from "../statusMeta"

/** Index of the sixth page step, after the five server steps. */
const DONE = STEPS.length
const TOTAL = STEPS.length + 1

const STEP_INFO: Record<SetupStep | "done", { label: string; title: string; description: string }> = {
  data: { label: "Data", title: "Folder data", description: "Semua produksi, profil, dan pengaturan OpenACE disimpan di folder ini." },
  agent: { label: "Agent", title: "Agent", description: "OpenACE menjalankan agent CLI di komputermu. Pasang minimal satu." },
  profile: { label: "Profil", title: "Profil agent", description: "Profil menentukan agent, model, dan effort yang dipakai peran." },
  keys: {
    label: "Kunci",
    title: "Kunci layanan",
    description: "Kunci disimpan terenkripsi dan tidak pernah ditampilkan kembali.",
  },
  render: { label: "Render", title: "Render", description: "Node.js dan Remotion untuk merender video." },
  done: { label: "Selesai", title: "Selesai", description: "Ringkasan setup. Langkah yang belum beres muncul sebagai pengingat di dashboard." },
}

const STATE_META: Record<StepState, { label: string; badge: string }> = {
  ready: { label: "Siap", badge: TONE_BADGE.success },
  skipped: { label: "Dilewati", badge: TONE_BADGE.neutral },
  todo: { label: "Belum", badge: TONE_BADGE.warning },
}

function StateBadge({ state }: { state: StepState }) {
  return (
    <Badge variant="outline" className={STATE_META[state].badge}>
      {STATE_META[state].label}
    </Badge>
  )
}

function ErrorAlert({ message }: { message: string }) {
  if (!message) return null
  return (
    <Alert variant="destructive">
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}

/** Full-screen onboarding: five server steps plus Selesai. */
export default function Setup({ initialStep, onClose }: { initialStep?: SetupStep; onClose: () => void }) {
  const [st, setSt] = useState<SetupStatus | null>(null)
  const [index, setIndex] = useState<number | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const s = await getSetup()
      setSt(s)
      setError("")
      setIndex((cur) => cur ?? (initialStep ? STEPS.indexOf(initialStep) : firstOpenStep(s)))
    } catch (e) {
      setError((e as Error).message)
    }
  }, [initialStep])

  // Reload on every step change: work done in a step (e.g. Remotion setup) changes its state.
  useEffect(() => {
    load()
  }, [load, index])

  async function act(fn: () => Promise<void>) {
    setBusy(true)
    try {
      await fn()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const later = () =>
    act(async () => {
      await finishSetup(true)
      onClose()
    })
  const skip = (step: SetupStep) =>
    act(async () => {
      await setupStep(step, "skip")
      setIndex((i) => (i ?? 0) + 1)
    })
  const confirmData = () =>
    act(async () => {
      await setupStep("data", "confirm")
      setIndex(1)
    })
  const createFirst = () =>
    act(async () => {
      await finishSetup(false)
      onClose()
      openNewProduction()
    })

  const step = index !== null && index < DONE ? STEPS[index] : null
  const info = STEP_INFO[step ?? "done"]
  const reachable = (i: number) => !!st && STEPS.slice(0, i).every((s) => canContinue(s, st))

  return (
    <div
      data-ui
      role="dialog"
      aria-modal="true"
      aria-labelledby="setup-title"
      className="fixed inset-0 z-50 overflow-y-auto bg-background text-foreground"
    >
      <div className="mx-auto flex min-h-full max-w-5xl flex-col gap-6 p-6">
        <header className="flex items-center justify-between gap-4 border-b pb-4">
          <div className="flex items-center gap-2">
            <Logo />
            <h1 id="setup-title" className="text-xl font-semibold tracking-tight">
              Selamat datang di OpenACE
            </h1>
          </div>
          {index !== null && (
            <span className="text-sm text-muted-foreground tabular-nums">
              Langkah {index + 1}/{TOTAL}
            </span>
          )}
        </header>

        <ErrorAlert message={error} />

        {!st || index === null ? (
          !error && <Skeleton className="h-64 w-full" />
        ) : (
          <div className="grid flex-1 gap-6 md:grid-cols-[12rem_minmax(0,1fr)]">
            <nav aria-label="Langkah setup">
              <ol className="flex flex-col gap-1">
                {[...STEPS, "done" as const].map((s, i) => (
                  <li key={s}>
                    <Button
                      variant="ghost"
                      disabled={!reachable(i)}
                      aria-current={i === index ? "step" : undefined}
                      onClick={() => setIndex(i)}
                      className={cn("h-9 w-full justify-start gap-2 px-2 font-normal", i === index && "bg-accent font-medium")}
                    >
                      <span className="flex size-5 items-center justify-center rounded-full border text-xs tabular-nums">
                        {s !== "done" && st.steps[s] === "ready" ? <CheckIcon className="size-3" /> : i + 1}
                      </span>
                      <span className="flex-1 text-left">{STEP_INFO[s].label}</span>
                    </Button>
                  </li>
                ))}
              </ol>
            </nav>

            <section className="min-w-0 space-y-4">
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <h2 className="text-lg font-semibold">{info.title}</h2>
                  {step && <StateBadge state={st.steps[step]} />}
                </div>
                <p className="text-sm text-muted-foreground">{info.description}</p>
              </div>
              {step === "data" && <DataStep st={st} busy={busy} onConfirm={confirmData} />}
              {step === "agent" && <AgentStep onChange={load} />}
              {step === "profile" && <ProfileStep onChange={load} />}
              {step === "keys" && <KeysStep onChange={load} />}
              {step === "render" && <RenderStep st={st} />}
              {step === null && <DoneStep st={st} busy={busy} onCreate={createFirst} />}
            </section>
          </div>
        )}

        <footer className="flex flex-wrap items-center justify-between gap-2 border-t pt-4">
          <Button variant="outline" disabled={busy || !index} onClick={() => setIndex((i) => (i ?? 1) - 1)}>
            Kembali
          </Button>
          <div className="flex flex-wrap gap-2">
            {st ? (
              <Button variant="ghost" disabled={busy} onClick={later}>
                Nanti saja
              </Button>
            ) : (
              <Button variant="ghost" onClick={onClose}>
                Tutup
              </Button>
            )}
            {(step === "keys" || step === "render") && (
              <Button variant="outline" disabled={busy} onClick={() => skip(step)}>
                Lewati
              </Button>
            )}
            {step && st && (
              <Button disabled={busy || !canContinue(step, st)} onClick={() => setIndex((i) => (i ?? 0) + 1)}>
                Lanjut
              </Button>
            )}
          </div>
        </footer>
      </div>
    </div>
  )
}

/** Polls GET /api/setup until the server answers from the new folder (or after it went away), up to a minute. */
async function waitForServer(prevHome: string): Promise<void> {
  let wentAway = false
  for (let i = 0; i < 60; i++) {
    await new Promise((r) => setTimeout(r, 1000))
    try {
      const s = await getSetup()
      if (wentAway || s.home !== prevHome) return
    } catch {
      wentAway = true
    }
  }
}

function DataStep({ st, busy, onConfirm }: { st: SetupStatus; busy: boolean; onConfirm: () => void }) {
  const [switching, setSwitching] = useState(false)

  async function pick() {
    try {
      const { path } = await pickHome()
      if (!path) return // dialog dibatalkan
      if (path === st.home) {
        onConfirm()
        return
      }
      setSwitching(true)
      await switchHome(path)
      await waitForServer(st.home)
      window.location.reload()
    } catch (e) {
      setSwitching(false)
      toast.error((e as Error).message)
    }
  }

  return (
    <div className="space-y-4">
      <dl className="grid gap-2 rounded-md border p-4 text-sm sm:grid-cols-[8rem_minmax(0,1fr)]">
        <dt className="text-muted-foreground">Folder data</dt>
        <dd className="break-all font-mono text-xs leading-5">{st.home}</dd>
        <dt className="text-muted-foreground">Database</dt>
        <dd>SQLite (openace.db)</dd>
      </dl>
      {st.homeHasData && (
        <p className="text-sm">
          Folder ini sudah berisi data: <span className="font-medium tabular-nums">{st.productions}</span> produksi.
        </p>
      )}
      {switching ? (
        <p className="text-sm text-muted-foreground">Menyalakan ulang OpenACE dengan folder baru…</p>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button disabled={busy} onClick={onConfirm}>
            Pakai folder ini
          </Button>
          {st.desktop && (
            <Button variant="outline" disabled={busy} onClick={pick}>
              Pilih folder lain
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

function AgentStep({ onChange }: { onChange: () => Promise<void> }) {
  const [agents, setAgents] = useState<AgentInfo[] | null>(null)
  const [error, setError] = useState("")
  const [checking, setChecking] = useState(false)
  const [term, setTerm] = useState<{ id: string; name: string } | null>(null)

  const load = useCallback(async () => {
    try {
      setAgents((await listAgents()) ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  async function recheck() {
    setChecking(true)
    try {
      await refreshPath()
      await load()
      await onChange()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setChecking(false)
    }
  }

  async function signin(a: AgentInfo) {
    try {
      const s = await signinAgent(a.id)
      setTerm({ id: s.id, name: a.name })
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  function closeTerm() {
    if (term) killSession(term.id).catch(() => {}) // sesi mungkin sudah selesai sendiri
    setTerm(null)
  }

  function copy(text: string) {
    navigator.clipboard.writeText(text).then(
      () => toast.success("Perintah disalin."),
      () => toast.error("Gagal menyalin perintah."),
    )
  }

  return (
    <div className="space-y-4">
      <ErrorAlert message={error} />
      {!agents && !error && <Skeleton className="h-28 w-full" />}
      {agents && (
        <div className="grid gap-3 sm:grid-cols-2">
          {agents.map((a) => (
            <div key={a.id} className="space-y-2 rounded-lg border p-4">
              <div className="flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold">{a.name}</h3>
                <Badge variant="outline" className={readyBadge(a.installed)}>
                  {a.installed ? `Terpasang${a.version ? ` · v${a.version}` : ""}` : "Belum terpasang"}
                </Badge>
              </div>
              {!a.installed && a.install && (
                <>
                  <div className="flex items-start gap-2">
                    <pre className="min-w-0 flex-1 overflow-auto rounded-md bg-muted/40 p-2 font-mono text-xs">{a.install}</pre>
                    <Button size="sm" variant="outline" onClick={() => copy(a.install)}>
                      <CopyIcon />
                      Salin
                    </Button>
                  </div>
                  {needsNode(a.install) && (
                    <p className={cn("text-xs", TONE_TEXT.warning)}>
                      Perintah ini butuh npm: pasang Node.js lebih dulu dari{" "}
                      <a className="underline underline-offset-4" href="https://nodejs.org" target="_blank" rel="noreferrer">
                        nodejs.org
                      </a>
                      .
                    </p>
                  )}
                </>
              )}
              {!a.installed && a.homepage && (
                <a
                  className="block break-all text-xs text-primary underline underline-offset-4"
                  href={a.homepage}
                  target="_blank"
                  rel="noreferrer"
                >
                  {a.homepage}
                </a>
              )}
              {a.installed && a.signIn && (
                <Button size="sm" variant="outline" disabled={!!term} onClick={() => signin(a)}>
                  Buka terminal untuk login
                </Button>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" disabled={checking} onClick={recheck}>
          Cek lagi
        </Button>
        <span className="text-xs text-muted-foreground">Setelah memasang agent, tekan Cek lagi.</span>
      </div>
      {term && (
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-2">
            <p className="text-sm">
              Login ke <span className="font-medium">{term.name}</span> di terminal ini. OpenACE tidak bisa memastikan
              agent sudah login.
            </p>
            <Button size="sm" variant="outline" onClick={closeTerm}>
              Tutup terminal
            </Button>
          </div>
          <div className="flex h-80 flex-col">
            <Terminal sessionId={term.id} />
          </div>
        </div>
      )}
    </div>
  )
}

function ProfileStep({ onChange }: { onChange: () => Promise<void> }) {
  const [profiles, setProfiles] = useState<Profile[] | null>(null)
  const [agents, setAgents] = useState<AgentInfo[]>([])
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    try {
      const [p, a] = await Promise.all([listProfiles(), listAgents()])
      setProfiles(p ?? [])
      setAgents(a ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  async function saved(p: Profile) {
    try {
      const { updated } = await setDefaultProfile(p.id)
      if (updated > 0) toast.success(`Profil ${p.name} jadi profil default untuk ${updated} peran.`)
    } catch (e) {
      toast.error((e as Error).message)
    }
    await load()
    await onChange()
  }

  const detected = agents.filter((a) => a.installed)
  return (
    <div className="space-y-4">
      <ErrorAlert message={error} />
      {!profiles && !error && <Skeleton className="h-16 w-full" />}
      {profiles && profiles.length > 0 && (
        <ul className="divide-y rounded-md border">
          {profiles.map((p) => (
            <li key={p.id} className="flex items-center gap-3 p-3">
              <AgentAvatar name={p.name} />
              <div className="min-w-0 text-sm">
                <div className="truncate font-medium">{p.name}</div>
                <div className="truncate text-xs text-muted-foreground">
                  {p.agentId}
                  {p.model && ` · ${p.model}`}
                  {p.effort && ` · ${p.effort}`}
                </div>
              </div>
            </li>
          ))}
        </ul>
      )}
      {profiles &&
        profiles.length === 0 &&
        (detected.length === 0 ? (
          <p className={cn("text-sm", TONE_TEXT.warning)}>Belum ada agent terpasang. Kembali ke langkah Agent dulu.</p>
        ) : (
          <div className="space-y-2">
            <p className="text-sm text-muted-foreground">
              Profil pertama dijadikan profil default untuk peran bawaan yang belum punya profil default.
            </p>
            <ProfileForm agents={detected} onSaved={saved} />
          </div>
        ))}
    </div>
  )
}

const KEYS = [
  { id: "gemini", label: "Gemini", hint: "Dianjurkan: dipakai suara Gemini dan mesin gambar bawaan." },
  { id: "elevenlabs", label: "ElevenLabs", hint: "Opsional: suara ElevenLabs." },
  { id: "openai", label: "OpenAI", hint: "Opsional: mesin gambar OpenAI." },
]

function KeysStep({ onChange }: { onChange: () => Promise<void> }) {
  const [creds, setCreds] = useState<CredentialStatus[] | null>(null)
  const [values, setValues] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState("")
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    try {
      setCreds(await listCredentials())
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  async function save(provider: string, label: string) {
    setSaving(provider)
    try {
      await saveCredential(provider, (values[provider] ?? "").trim())
      setValues((v) => ({ ...v, [provider]: "" })) // nilai tidak disimpan di UI setelah dikirim
      toast.success(`Kunci ${label} disimpan.`)
      await load()
      await onChange()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setSaving("")
    }
  }

  const geminiSet = creds?.find((c) => c.provider === "gemini")?.set
  return (
    <div className="space-y-4">
      <ErrorAlert message={error} />
      {!creds && !error && <Skeleton className="h-32 w-full" />}
      {creds && (
        <ul className="divide-y rounded-md border">
          {KEYS.map((k) => {
            const set = creds.find((c) => c.provider === k.id)?.set ?? false
            const val = values[k.id] ?? ""
            return (
              <li key={k.id} className="flex flex-wrap items-center justify-between gap-3 p-3">
                <div className="min-w-40 space-y-1">
                  <div className="flex items-center gap-2">
                    <Label htmlFor={`setup-key-${k.id}`} className="text-sm font-medium">
                      {k.label}
                    </Label>
                    <Badge variant="outline" className={readyBadge(set)}>
                      {set ? "terisi" : "belum diisi"}
                    </Badge>
                  </div>
                  <p className="text-xs text-muted-foreground">{k.hint}</p>
                </div>
                <form
                  className="flex flex-wrap items-center gap-2"
                  onSubmit={(e) => {
                    e.preventDefault()
                    save(k.id, k.label)
                  }}
                >
                  <Input
                    id={`setup-key-${k.id}`}
                    type="password"
                    autoComplete="off"
                    className="w-56"
                    value={val}
                    onChange={(e) => setValues((v) => ({ ...v, [k.id]: e.target.value }))}
                    placeholder={set ? "Ganti kunci" : "Tempel kunci"}
                  />
                  <Button type="submit" disabled={!val.trim() || saving === k.id}>
                    Simpan
                  </Button>
                </form>
              </li>
            )
          })}
        </ul>
      )}
      {creds && !geminiSet && <p className={cn("text-sm", TONE_TEXT.warning)}>{reminderText("keys")}</p>}
    </div>
  )
}

/** What the Node button offers. TODO(merge): replace with nodeAction from prereqs.ts (Task 4). */
function nodeButton(n: NodeStatus): "install" | "update" | null {
  const v = n.version.replace(/^v/, "")
  const major = Number.parseInt(v, 10)
  if (!n.path || !(major >= 18)) return "install"
  if (n.managed && n.wanted && v !== n.wanted.replace(/^v/, "")) return "update"
  return null
}

function RenderStep({ st }: { st: SetupStatus }) {
  const [node, setNode] = useState<NodeStatus | null>(null)
  const [error, setError] = useState("")
  const [remotionKey, setRemotionKey] = useState(0)
  const watchUntil = useRef(0)
  const prevState = useRef<string | undefined>(undefined)
  const logRef = useRef<HTMLPreElement>(null)

  const load = useCallback(async () => {
    try {
      const p = await getPrereqs()
      setNode(p.node ?? null)
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  // Poll while installing, and for a few seconds after the 202 in case the state flips late.
  useEffect(() => {
    if (node?.state !== "installing" && Date.now() >= watchUntil.current) return
    const id = setTimeout(load, 1500)
    return () => clearTimeout(id)
  }, [node, load])

  // A fresh Node changes what Remotion setup sees: remount it.
  useEffect(() => {
    if (prevState.current === "installing" && node?.state === "ready") setRemotionKey((k) => k + 1)
    prevState.current = node?.state
  }, [node])

  const lines = node?.log ?? []
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [lines.length])

  async function install() {
    setError("")
    try {
      await installNode()
      watchUntil.current = Date.now() + 10_000
      toast.success("Pemasangan Node dimulai.")
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
  }

  const action = node ? nodeButton(node) : null
  const installing = node?.state === "installing"
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle>Node.js</CardTitle>
          <CardDescription>Dipakai Remotion untuk merender. Node terkelola dipasang ke folder OpenACE.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <ErrorAlert message={error} />
          {!node && !error && <Skeleton className="h-10 w-full" />}
          {node && (
            <>
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">Node.js:</span>
                {node.path ? (
                  <span className="text-muted-foreground">
                    v{node.version.replace(/^v/, "")} · {node.managed ? "terkelola OpenACE" : "dari sistem"}
                  </span>
                ) : (
                  <span className="text-muted-foreground">Node.js tidak ditemukan</span>
                )}
                {(installing || node.state === "failed") && (
                  <Badge variant="outline" className={readyBadge(false)}>
                    {prereqLabel(node.state)}
                  </Badge>
                )}
              </div>
              {action && (
                <Button disabled={installing} onClick={install}>
                  {action === "update" ? "Perbarui Node" : "Pasang Node"}
                </Button>
              )}
              {lines.length > 0 && (
                <pre ref={logRef} className="max-h-64 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
                  {lines.join("\n")}
                </pre>
              )}
            </>
          )}
        </CardContent>
      </Card>
      <RemotionSetup key={remotionKey} />
      {st.steps.render !== "ready" && <p className={cn("text-sm", TONE_TEXT.warning)}>{reminderText("render")}</p>}
      <p className="text-sm text-muted-foreground">Opsional: yt-dlp untuk mengunduh video referensi.</p>
      <ClonerPrereqs />
    </div>
  )
}

function DoneStep({ st, busy, onCreate }: { st: SetupStatus; busy: boolean; onCreate: () => void }) {
  return (
    <div className="space-y-4">
      <ul className="divide-y rounded-md border">
        {STEPS.map((s) => (
          <li key={s} className="flex items-center justify-between gap-3 p-3 text-sm">
            <span className="font-medium">{STEP_INFO[s].label}</span>
            <StateBadge state={st.steps[s]} />
          </li>
        ))}
      </ul>
      <Button disabled={busy} onClick={onCreate}>
        Buat produksi pertama
      </Button>
    </div>
  )
}
