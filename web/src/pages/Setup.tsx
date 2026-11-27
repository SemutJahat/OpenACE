import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { CheckIcon, CopyIcon } from "@radix-ui/react-icons"
import {
  finishSetup,
  getSetup,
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
  HTTPError,
  type AgentInfo,
  type CredentialStatus,
  type Profile,
} from "../api"
import { openNewProduction } from "../nav"
import { plural } from "@/lib/plural"
import {
  STEPS,
  canContinue,
  GIT_BASH_TEXT,
  commandLinkText,
  firstOpenStep,
  needsNode,
  reminderText,
  waitForSwitch,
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
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import { readyBadge, TONE_BADGE, TONE_TEXT } from "../statusMeta"

/** Index of the sixth page step, after the five server steps. */
const DONE = STEPS.length
const TOTAL = STEPS.length + 1

const STEP_INFO: Record<SetupStep | "done", { label: string; title: string; description: string }> = {
  data: { label: "Data", title: "Data folder", description: "All your productions, profiles and OpenACE settings are stored in this folder." },
  agent: { label: "Agent", title: "Agent", description: "OpenACE runs CLI agents on your computer. Install at least one." },
  profile: { label: "Profile", title: "Agent profile", description: "A profile sets the agent, model and effort a role uses." },
  keys: {
    label: "Keys",
    title: "Service keys",
    description: "Keys are stored encrypted and never shown again.",
  },
  render: { label: "Render", title: "Render", description: "Node.js and Remotion, used to render videos." },
  done: { label: "Done", title: "Done", description: "A summary of your setup. Steps still open show up as reminders on the dashboard." },
}

const STATE_META: Record<StepState, { label: string; badge: string }> = {
  ready: { label: "Ready", badge: TONE_BADGE.success },
  skipped: { label: "Skipped", badge: TONE_BADGE.neutral },
  todo: { label: "To do", badge: TONE_BADGE.warning },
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

/** Full-screen onboarding: five server steps plus Done. */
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
      <div className="mx-auto flex min-h-full max-w-5xl flex-col gap-4 p-4 sm:gap-6 sm:p-6">
        <header className="flex items-center justify-between gap-4 border-b pb-4">
          <div className="flex items-center gap-2">
            <Logo />
            <h1 id="setup-title" className="text-xl font-semibold tracking-tight">
              Welcome to OpenACE
            </h1>
          </div>
          {index !== null && (
            <span className="text-sm text-muted-foreground tabular-nums">
              Step {index + 1}/{TOTAL}
            </span>
          )}
        </header>

        <ErrorAlert message={error} />

        {!st || index === null ? (
          !error && <Skeleton className="h-64 w-full" />
        ) : (
          <div className="grid flex-1 gap-6 md:grid-cols-[12rem_minmax(0,1fr)]">
            <nav aria-label="Setup steps">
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
              {step === "agent" && <AgentStep st={st} onChange={load} />}
              {step === "profile" && <ProfileStep onChange={load} />}
              {step === "keys" && <KeysStep onChange={load} />}
              {step === "render" && <RenderStep st={st} />}
              {step === null && <DoneStep st={st} busy={busy} onCreate={createFirst} />}
            </section>
          </div>
        )}

        <footer className="flex flex-wrap items-center justify-between gap-2 border-t pt-4">
          <Button variant="outline" disabled={busy || !index} onClick={() => setIndex((i) => (i ?? 1) - 1)}>
            Back
          </Button>
          <div className="flex flex-wrap gap-2">
            {st ? (
              <Button variant="ghost" disabled={busy} onClick={later}>
                Later
              </Button>
            ) : (
              <Button variant="ghost" onClick={onClose}>
                Close
              </Button>
            )}
            {(step === "keys" || step === "render") && (
              <Button variant="outline" disabled={busy} onClick={() => skip(step)}>
                Skip
              </Button>
            )}
            {step && st && (
              <Button disabled={busy || !canContinue(step, st)} onClick={() => setIndex((i) => (i ?? 0) + 1)}>
                Continue
              </Button>
            )}
          </div>
        </footer>
      </div>
    </div>
  )
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms))

function DataStep({ st, busy, onConfirm }: { st: SetupStatus; busy: boolean; onConfirm: () => void }) {
  const [switching, setSwitching] = useState(false)

  async function pick() {
    try {
      const { path } = await pickHome()
      if (!path) return // dialog canceled
      if (path === st.home) {
        onConfirm()
        return
      }
      setSwitching(true)
      try {
        await switchHome(path)
      } catch (e) {
        // The server restarts on the new folder; if it goes away before the
        // 202 arrives, the fetch fails at the network level. Keep waiting.
        if (e instanceof HTTPError) throw e
      }
      if ((await waitForSwitch(st.home, getSetup, sleep)) === "failed") {
        // The new folder did not start and the old one runs again.
        setSwitching(false)
        toast.error("Couldn't switch the data folder. OpenACE is still using the old one.")
        return
      }
      window.location.reload()
    } catch (e) {
      setSwitching(false)
      toast.error((e as Error).message)
    }
  }

  return (
    <div className="space-y-4">
      <dl className="grid gap-2 rounded-md border p-4 text-sm sm:grid-cols-[8rem_minmax(0,1fr)]">
        <dt className="text-muted-foreground">Data folder</dt>
        <dd className="break-all font-mono text-xs leading-5">{st.home}</dd>
        <dt className="text-muted-foreground">Database</dt>
        <dd>SQLite (openace.db)</dd>
      </dl>
      {st.homeHasData && (
        <p className="text-sm">
          This folder already has data: <span className="font-medium tabular-nums">{plural(st.productions, "production")}</span>.
        </p>
      )}
      {switching ? (
        <p className="text-sm text-muted-foreground">Restarting OpenACE with the new folder…</p>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button disabled={busy} onClick={onConfirm}>
            Use this folder
          </Button>
          {st.desktop && (
            <Button variant="outline" disabled={busy} onClick={pick}>
              Choose another folder
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

function AgentStep({ st, onChange }: { st: SetupStatus; onChange: () => Promise<void> }) {
  const [agents, setAgents] = useState<AgentInfo[] | null>(null)
  const [error, setError] = useState("")
  const [checking, setChecking] = useState(false)
  const [term, setTerm] = useState<{ id: string; name: string } | null>(null)

  // The sign-in session ends with the step too (leaving it, or closing the
  // setup): left running it would count as a running task.
  const termId = useRef<string | null>(null)
  useEffect(() => {
    termId.current = term?.id ?? null
  }, [term])
  useEffect(
    () => () => {
      if (termId.current) killSession(termId.current).catch(() => {}) // the session may have ended on its own
    },
    [],
  )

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
    if (term) killSession(term.id).catch(() => {}) // the session may have ended on its own
    setTerm(null)
  }

  function copy(text: string) {
    navigator.clipboard.writeText(text).then(
      () => toast.success("Command copied."),
      () => toast.error("Couldn't copy the command."),
    )
  }

  return (
    <div className="space-y-4">
      <ErrorAlert message={error} />
      {st.commandLinkError && (
        <Alert>
          <AlertDescription className={TONE_TEXT.warning}>{commandLinkText(st.commandLinkError)}</AlertDescription>
        </Alert>
      )}
      {st.gitBashMissing && (
        <Alert>
          <AlertDescription className={TONE_TEXT.warning}>{GIT_BASH_TEXT}</AlertDescription>
        </Alert>
      )}
      {!agents && !error && <Skeleton className="h-28 w-full" />}
      {agents && (
        <div className="grid gap-3 sm:grid-cols-2">
          {agents.map((a) => (
            <div key={a.id} className="min-w-0 space-y-2 rounded-lg border p-3">
              <div className="flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold">{a.name}</h3>
                <Badge variant="outline" className={readyBadge(a.installed)}>
                  {a.installed ? `Installed${a.version ? ` · v${a.version}` : ""}` : "Not installed"}
                </Badge>
              </div>
              {!a.installed && a.install && (
                <>
                  <div className="flex items-start gap-2">
                    <pre className="min-w-0 flex-1 overflow-auto rounded-md bg-muted/40 p-2 font-mono text-xs">{a.install}</pre>
                    <Button size="sm" variant="outline" onClick={() => copy(a.install)}>
                      <CopyIcon />
                      Copy
                    </Button>
                  </div>
                  {needsNode(a.install) && (
                    <p className={cn("text-xs", TONE_TEXT.warning)}>
                      This command needs npm: install Node.js first from{" "}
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
                  Open a terminal to sign in
                </Button>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" disabled={checking} onClick={recheck}>
          Check again
        </Button>
        <span className="text-xs text-muted-foreground">After installing an agent, press Check again.</span>
      </div>
      {term && (
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-2">
            <p className="text-sm">
              Sign in to <span className="font-medium">{term.name}</span> in this terminal. OpenACE can't confirm
              the agent is signed in.
            </p>
            <Button size="sm" variant="outline" onClick={closeTerm}>
              Close terminal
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
      if (updated > 0) toast.success(`${p.name} is now the default profile for ${plural(updated, "role")}.`)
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
          <p className={cn("text-sm", TONE_TEXT.warning)}>No agents installed yet. Go back to the Agent step first.</p>
        ) : (
          <div className="space-y-2">
            <p className="text-sm text-muted-foreground">
              Your first profile becomes the default for built-in roles that don't have a default profile yet.
            </p>
            <ProfileForm agents={detected} onSaved={saved} />
          </div>
        ))}
    </div>
  )
}

const KEYS = [
  { id: "gemini", label: "Gemini", hint: "Recommended: used by Gemini voices and the built-in image engine." },
  { id: "elevenlabs", label: "ElevenLabs", hint: "Optional: ElevenLabs voices." },
  { id: "openai", label: "OpenAI", hint: "Optional: the OpenAI image engine." },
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
      setValues((v) => ({ ...v, [provider]: "" })) // the value is not kept in the UI after it is sent
      toast.success(`${label} key saved.`)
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
                      {set ? "set" : "not set"}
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
                    placeholder={set ? "Replace key" : "Paste key"}
                  />
                  <Button type="submit" disabled={!val.trim() || saving === k.id}>
                    Save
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

function RenderStep({ st }: { st: SetupStatus }) {
  return (
    <div className="space-y-4">
      <RemotionSetup />
      {st.steps.render !== "ready" && <p className={cn("text-sm", TONE_TEXT.warning)}>{reminderText("render")}</p>}
      <p className="text-sm text-muted-foreground">Optional: yt-dlp, for downloading reference videos.</p>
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
        Create your first production
      </Button>
    </div>
  )
}
