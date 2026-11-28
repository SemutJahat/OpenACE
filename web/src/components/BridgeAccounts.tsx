import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import {
  addBridgeAccount,
  deleteBridgeAccount,
  listBridgeAccounts,
  refreshBridgeAccounts,
  renameBridgeAccount,
  reorderBridgeAccounts,
  signInBridgeAccount,
  type BridgeAccount,
} from "../api"
import { moveId } from "../accounts"
import { isAbort, quotaLine, statusLine } from "../bridgeAccounts"
import { fmtClock } from "./ServiceKeys"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { ArrowDownIcon, ArrowUpIcon } from "@radix-ui/react-icons"
import { TONE_BADGE } from "../statusMeta"

/** How often the list refreshes while the card is on screen. */
const REFRESH_MS = 60_000

/** A sign-in in progress: id of the account signing in again, or "" for a new account. */
type Signing = { id: string; controller: AbortController }

/** Google accounts the Gemini (bridge) agent rotates through, in failover order. */
export function BridgeAccounts() {
  const [accounts, setAccounts] = useState<BridgeAccount[] | null>(null)
  const [error, setError] = useState("")
  const [edit, setEdit] = useState<{ id: string; value: string } | null>(null)
  const [label, setLabel] = useState("")
  const [signing, setSigning] = useState<Signing | null>(null)
  const [toDelete, setToDelete] = useState<BridgeAccount | null>(null)
  const [refreshing, setRefreshing] = useState(false)
  const [stale, setStale] = useState(false)
  const signingRef = useRef<Signing | null>(null)
  const mounted = useRef(true)
  const autoBusy = useRef(false)

  const load = useCallback(async () => {
    try {
      setAccounts(await listBridgeAccounts())
      setError("")
    } catch (e) {
      // e.g. 503 "The Gemini bridge is not running.": shown instead of the list.
      setAccounts(null)
      setError((e as Error).message)
    }
  }, [])
  /** Live quota needs the refresh call; the list alone is the bridge's cached view. A failed automatic
   * refresh still loads the cached list and shows a quiet line. */
  const autoRefresh = useCallback(async () => {
    if (autoBusy.current || signingRef.current) return
    autoBusy.current = true
    try {
      await refreshBridgeAccounts()
      if (mounted.current) setStale(false)
    } catch {
      if (mounted.current) setStale(true)
    } finally {
      autoBusy.current = false
    }
    if (mounted.current) await load()
  }, [load])
  useEffect(() => {
    mounted.current = true
    autoRefresh()
    const t = setInterval(autoRefresh, REFRESH_MS)
    return () => {
      mounted.current = false
      clearInterval(t)
      signingRef.current?.controller.abort()
    }
  }, [autoRefresh])

  /** Runs fn, reports the outcome, reloads. Resolves false when fn failed. */
  async function act(fn: () => Promise<unknown>, okMsg: string): Promise<boolean> {
    setError("")
    try {
      await fn()
      if (!mounted.current) return true
      toast.success(okMsg)
      await load()
      return true
    } catch (e) {
      // A cancelled sign-in, or one cut short by leaving the page, is not an error.
      if (isAbort(e) || !mounted.current) return false
      setError((e as Error).message)
      toast.error((e as Error).message)
      return false
    }
  }

  /** A sign-in opens a browser window and can take minutes; Cancel aborts the request. */
  async function signIn(id: string, run: (signal: AbortSignal) => Promise<unknown>, okMsg: string): Promise<boolean> {
    const s: Signing = { id, controller: new AbortController() }
    signingRef.current = s
    setSigning(s)
    try {
      return await act(() => run(s.controller.signal), okMsg)
    } finally {
      const cancelled = s.controller.signal.aborted && mounted.current
      signingRef.current = null
      if (mounted.current) setSigning(null)
      if (cancelled) {
        toast.message("Sign-in cancelled.")
        setError("")
        await load()
      }
    }
  }

  async function add() {
    const name = label.trim()
    if (!name) return
    if (await signIn("", (signal) => addBridgeAccount(name, signal), "Account added.")) setLabel("")
  }

  async function refresh() {
    setRefreshing(true)
    if (await act(() => refreshBridgeAccounts(), "Quota refreshed.")) setStale(false)
    setRefreshing(false)
  }

  async function saveEdit(e: { id: string; value: string }) {
    const v = e.value.trim()
    if (!v) return
    if (await act(() => renameBridgeAccount(e.id, v), "Account renamed.")) setEdit(null)
  }

  const ids = (accounts ?? []).map((a) => a.id)
  const busy = !!signing

  return (
    <section className="space-y-2 rounded-md border p-3" aria-label="Google accounts">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-medium">Google accounts</h3>
        <div className="flex items-center gap-2">
          <span className="text-xs text-muted-foreground">
            {accounts && `${accounts.length} account${accounts.length === 1 ? "" : "s"}`}
          </span>
          <Button size="sm" variant="outline" disabled={refreshing || busy} onClick={refresh}>
            Refresh
          </Button>
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        When an account runs out of quota, the next one in the list takes over. Sign-in happens in a browser window.
      </p>
      {stale && !error && <p className="text-xs text-muted-foreground">Could not refresh quota just now.</p>}
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {!accounts && !error && <Skeleton className="h-16 w-full" />}
      {accounts && accounts.length > 0 && (
        <ol className="divide-y rounded-md border">
          {accounts.map((a, i) => {
            const editing = edit?.id === a.id ? edit : null
            const orphan = a.status === "needs_sign_in" && !a.email
            const bad = a.status === "needs_sign_in" || a.status === "blocked"
            const signingThis = signing?.id === a.id
            return (
              <li key={a.id} className="flex flex-wrap items-start gap-3 p-2">
                <span className="w-5 pt-1 text-right text-xs text-muted-foreground tabular-nums">{i + 1}</span>
                <div className="min-w-40 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium">{a.label}</span>
                    {a.email && <span className="text-xs break-all text-muted-foreground">{a.email}</span>}
                    {a.status === "ready" && (
                      <Badge variant="outline" className={TONE_BADGE.success}>
                        Ready
                      </Badge>
                    )}
                    {a.lastUsedAt && (
                      <span className="text-xs text-muted-foreground">Used {fmtClock(a.lastUsedAt)}</span>
                    )}
                  </div>
                  {a.status !== "ready" && (
                    <div className={bad ? "text-xs text-destructive" : "text-xs"}>{statusLine(a, fmtClock)}</div>
                  )}
                  {a.quota.map((q) => (
                    <div key={q.label} className="text-xs text-muted-foreground">
                      {quotaLine(q, fmtClock)}
                    </div>
                  ))}
                  {a.models.length > 0 && (
                    <div className="text-xs break-words text-muted-foreground">Models: {a.models.join(", ")}</div>
                  )}
                  {signingThis && (
                    <div className="flex flex-wrap items-center gap-2 pt-1 text-xs">
                      <span role="status">Waiting for sign-in in the browser window…</span>
                      <Button size="sm" variant="ghost" onClick={() => signing?.controller.abort()}>
                        Cancel
                      </Button>
                    </div>
                  )}
                  {editing && (
                    <form
                      className="flex flex-wrap items-center gap-2 pt-1"
                      onSubmit={(ev) => {
                        ev.preventDefault()
                        saveEdit(editing)
                      }}
                    >
                      <Input
                        autoFocus
                        autoComplete="off"
                        className="h-8 w-56"
                        maxLength={60}
                        value={editing.value}
                        onChange={(ev) => setEdit({ ...editing, value: ev.target.value })}
                        placeholder="Label"
                        aria-label={`New label for ${a.label}`}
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
                    disabled={i === 0 || busy}
                    aria-label={`Move ${a.label} up`}
                    onClick={() => act(() => reorderBridgeAccounts(moveId(ids, a.id, -1)), "Order saved.")}
                  >
                    <ArrowUpIcon />
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    disabled={i === accounts.length - 1 || busy}
                    aria-label={`Move ${a.label} down`}
                    onClick={() => act(() => reorderBridgeAccounts(moveId(ids, a.id, 1)), "Order saved.")}
                  >
                    <ArrowDownIcon />
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => setEdit({ id: a.id, value: a.label })}>
                    Rename
                  </Button>
                  {!orphan && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={busy}
                      onClick={() => signIn(a.id, (signal) => signInBridgeAccount(a.id, signal), "Signed in again.")}
                    >
                      Sign in again
                    </Button>
                  )}
                  <Button size="sm" variant="outline" disabled={busy} onClick={() => setToDelete(a)}>
                    Delete
                  </Button>
                </div>
              </li>
            )
          })}
        </ol>
      )}
      {accounts && (
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(ev) => {
            ev.preventDefault()
            add()
          }}
        >
          <Input
            className="h-8 w-48"
            maxLength={60}
            value={label}
            onChange={(ev) => setLabel(ev.target.value)}
            placeholder="Label"
            aria-label="Google account label"
            disabled={busy}
          />
          <Button size="sm" type="submit" disabled={!label.trim() || busy}>
            Add account
          </Button>
          {signing?.id === "" && (
            <>
              <span role="status" className="text-xs">
                Waiting for sign-in in the browser window…
              </span>
              <Button size="sm" type="button" variant="ghost" onClick={() => signing.controller.abort()}>
                Cancel
              </Button>
            </>
          )}
        </form>
      )}
      <ConfirmDialog
        open={!!toDelete}
        onOpenChange={(o) => !o && setToDelete(null)}
        title={`Delete ${toDelete?.label ?? ""}?`}
        description="The account's sign-in is removed from OpenACE."
        confirmLabel="Delete"
        destructive
        onConfirm={async () => {
          if (!toDelete) return
          const ok = await act(() => deleteBridgeAccount(toDelete.id), "Account deleted.")
          if (!ok) throw new Error("not deleted")
        }}
      />
    </section>
  )
}
