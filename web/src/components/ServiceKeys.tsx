import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import {
  addAccount,
  deleteAccount,
  listCredentials,
  reorderAccounts,
  updateAccount,
  type CredentialAccount,
  type CredentialStatus,
} from "../api"
import { moveId, restLine } from "../accounts"
import { SETUP_CLOSED_EVENT } from "../nav"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { ArrowDownIcon, ArrowUpIcon } from "@radix-ui/react-icons"
import { TONE_BADGE } from "../statusMeta"

const PROVIDERS = [
  {
    id: "gemini",
    label: "Gemini",
    help: "Extra Gemini keys only add capacity if they come from different Google Cloud projects.",
  },
  { id: "openai", label: "OpenAI", help: "" },
]

/** How often the list refreshes while an account is resting. */
const RESTING_REFRESH_MS = 30_000

export function fmtClock(iso: string) {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const sameDay = d.toDateString() === new Date().toDateString()
  return sameDay
    ? d.toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
}

/** What the owner is typing into one account row: a new label or a new key. */
type Edit = { id: string; mode: "rename" | "key"; value: string }

/** The Service keys card: each provider's accounts in failover order. */
export function Credentials() {
  const [creds, setCreds] = useState<CredentialStatus[] | null>(null)
  const [error, setError] = useState("")
  const [edit, setEdit] = useState<Edit | null>(null)
  const [adding, setAdding] = useState<Record<string, { label: string; value: string }>>({})
  const [toDelete, setToDelete] = useState<{ provider: string; account: CredentialAccount } | null>(null)

  const load = useCallback(async () => {
    try {
      setCreds(await listCredentials())
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
    // Setup's Keys step saves keys too.
    window.addEventListener(SETUP_CLOSED_EVENT, load)
    return () => window.removeEventListener(SETUP_CLOSED_EVENT, load)
  }, [load])

  const resting = !!creds?.some((c) => c.accounts.some((a) => a.rests.some((r) => r.until)))
  useEffect(() => {
    if (!resting) return
    const t = setInterval(load, RESTING_REFRESH_MS)
    return () => clearInterval(t)
  }, [resting, load])

  /** Runs fn, reports the outcome, reloads. Resolves false when fn failed. */
  async function act(fn: () => Promise<void>, okMsg: string): Promise<boolean> {
    setError("")
    try {
      await fn()
      toast.success(okMsg)
      await load()
      return true
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
      return false
    }
  }

  async function saveEdit(provider: string, e: Edit) {
    const v = e.value.trim()
    if (!v) return
    const ok = await act(
      () => updateAccount(provider, e.id, e.mode === "rename" ? { label: v } : { value: v }),
      e.mode === "rename" ? "Account renamed." : "Key replaced.",
    )
    // The key is not kept in the UI after it is sent, whatever the outcome.
    if (ok || e.mode === "key") setEdit(null)
  }

  async function add(provider: string, label: string, hasAccounts: boolean) {
    const a = adding[provider] ?? { label: "", value: "" }
    const name = a.label.trim() || (hasAccounts ? "" : "Default")
    const value = a.value.trim()
    if (!name || !value) return
    const ok = await act(() => addAccount(provider, name, value), `${label} account added.`)
    setAdding((m) => ({ ...m, [provider]: ok ? { label: "", value: "" } : { label: a.label, value: "" } }))
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Service keys</CardTitle>
        <CardDescription>
          Keys are stored encrypted and never shown again. When an account hits its limit, the next one in the list
          takes over.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!creds && !error && <Skeleton className="h-24 w-full" />}
        {creds &&
          PROVIDERS.map((p) => {
            const accounts = creds.find((x) => x.provider === p.id)?.accounts ?? []
            const ids = accounts.map((a) => a.id)
            const add_ = adding[p.id] ?? { label: "", value: "" }
            const canAdd = !!add_.value.trim() && (!!add_.label.trim() || accounts.length === 0)
            return (
              <section key={p.id} className="space-y-2 rounded-md border p-3" aria-label={`${p.label} accounts`}>
                <div className="flex items-center justify-between gap-2">
                  <h3 className="text-sm font-medium">{p.label}</h3>
                  <span className="text-xs text-muted-foreground">
                    {accounts.length === 0
                      ? "not set"
                      : `${accounts.length} account${accounts.length === 1 ? "" : "s"}`}
                  </span>
                </div>
                {accounts.length > 0 && (
                  <ol className="divide-y rounded-md border">
                    {accounts.map((a, i) => {
                      const editing = edit?.id === a.id ? edit : null
                      return (
                        <li key={a.id} className="flex flex-wrap items-start gap-3 p-2">
                          <span className="w-5 pt-1 text-right text-xs text-muted-foreground tabular-nums">{i + 1}</span>
                          <div className="min-w-40 flex-1 space-y-1">
                            <div className="flex flex-wrap items-center gap-2">
                              <span className="text-sm font-medium">{a.label}</span>
                              {a.rests.length === 0 && (
                                <Badge variant="outline" className={TONE_BADGE.success}>
                                  Ready
                                </Badge>
                              )}
                              {a.lastUsedAt && (
                                <span className="text-xs text-muted-foreground">Used {fmtClock(a.lastUsedAt)}</span>
                              )}
                            </div>
                            {a.rests.map((r) => (
                              <div key={r.use} className="text-xs">
                                <div className={r.kind === "refused" ? "text-destructive" : ""}>
                                  {restLine(r, fmtClock)}
                                </div>
                                {r.message && <div className="break-words text-muted-foreground">{r.message}</div>}
                              </div>
                            ))}
                            {editing && (
                              <form
                                className="flex flex-wrap items-center gap-2 pt-1"
                                onSubmit={(ev) => {
                                  ev.preventDefault()
                                  saveEdit(p.id, editing)
                                }}
                              >
                                <Input
                                  autoFocus
                                  type={editing.mode === "key" ? "password" : "text"}
                                  autoComplete="off"
                                  className="h-8 w-56"
                                  maxLength={editing.mode === "rename" ? 60 : undefined}
                                  value={editing.value}
                                  onChange={(ev) => setEdit({ ...editing, value: ev.target.value })}
                                  placeholder={editing.mode === "key" ? "Paste the new key" : "Label"}
                                  aria-label={editing.mode === "key" ? `New key for ${a.label}` : `New label for ${a.label}`}
                                />
                                <Button size="sm" type="submit" disabled={!editing.value.trim()}>
                                  Save
                                </Button>
                                <Button size="sm" type="button" variant="ghost" onClick={() => setEdit(null)}>
                                  Cancel
                                </Button>
                              </form>
                            )}
                          </div>
                          <div className="flex flex-wrap items-center gap-1">
                            <Button
                              size="icon-sm"
                              variant="ghost"
                              disabled={i === 0}
                              aria-label={`Move ${a.label} up`}
                              onClick={() => act(() => reorderAccounts(p.id, moveId(ids, a.id, -1)), "Order saved.")}
                            >
                              <ArrowUpIcon />
                            </Button>
                            <Button
                              size="icon-sm"
                              variant="ghost"
                              disabled={i === accounts.length - 1}
                              aria-label={`Move ${a.label} down`}
                              onClick={() => act(() => reorderAccounts(p.id, moveId(ids, a.id, 1)), "Order saved.")}
                            >
                              <ArrowDownIcon />
                            </Button>
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => setEdit({ id: a.id, mode: "rename", value: a.label })}
                            >
                              Rename
                            </Button>
                            <Button size="sm" variant="outline" onClick={() => setEdit({ id: a.id, mode: "key", value: "" })}>
                              Replace key
                            </Button>
                            <Button size="sm" variant="outline" onClick={() => setToDelete({ provider: p.id, account: a })}>
                              Delete
                            </Button>
                          </div>
                        </li>
                      )
                    })}
                  </ol>
                )}
                <form
                  className="flex flex-wrap items-center gap-2"
                  onSubmit={(ev) => {
                    ev.preventDefault()
                    add(p.id, p.label, accounts.length > 0)
                  }}
                >
                  <Input
                    className="h-8 w-40"
                    maxLength={60}
                    value={add_.label}
                    onChange={(ev) => setAdding((m) => ({ ...m, [p.id]: { ...add_, label: ev.target.value } }))}
                    placeholder={accounts.length === 0 ? "Default" : "Label"}
                    aria-label={`${p.label} account label`}
                  />
                  <Input
                    type="password"
                    autoComplete="off"
                    className="h-8 w-56"
                    value={add_.value}
                    onChange={(ev) => setAdding((m) => ({ ...m, [p.id]: { ...add_, value: ev.target.value } }))}
                    placeholder="Paste key"
                    aria-label={`${p.label} key`}
                  />
                  <Button size="sm" type="submit" disabled={!canAdd}>
                    Add account
                  </Button>
                </form>
                {p.help && <p className="text-xs text-muted-foreground">{p.help}</p>}
              </section>
            )
          })}
      </CardContent>
      <ConfirmDialog
        open={!!toDelete}
        onOpenChange={(o) => !o && setToDelete(null)}
        title={`Delete ${toDelete?.account.label ?? ""}?`}
        description="The stored key is removed. Calls use the remaining accounts."
        confirmLabel="Delete"
        destructive
        onConfirm={async () => {
          if (!toDelete) return
          const ok = await act(() => deleteAccount(toDelete.provider, toDelete.account.id), "Account deleted.")
          if (!ok) throw new Error("not deleted")
        }}
      />
    </Card>
  )
}
