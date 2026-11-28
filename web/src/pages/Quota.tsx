import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { PersonIcon } from "@radix-ui/react-icons"
import {
  deleteBridgeAccount,
  listBridgeAccounts,
  refreshBridgeAccount,
  refreshBridgeAccounts,
  renameBridgeAccount,
  reorderBridgeAccounts,
  setBridgeAccountEnabled,
  startBridgeLogin,
  waitBridgeLogin,
  type BridgeAccount,
} from "../api"
import { moveId } from "../accounts"
import { isAbort } from "../bridgeAccounts"
import { cancelSigning, LoginPanel, type Signing } from "@/components/quota/LoginPanel"
import { QuotaAccountCard } from "@/components/quota/QuotaAccountCard"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"

/** How often quota is re-read and the countdowns redraw. The server sends no bridge event, so it polls. */
const REFRESH_MS = 60_000

/** Google accounts the Antigravity (bridge) agent rotates through, in failover order. */
export default function Quota() {
  const [accounts, setAccounts] = useState<BridgeAccount[] | null>(null)
  const [error, setError] = useState("")
  const [now, setNow] = useState(() => new Date())
  const [label, setLabel] = useState("")
  const [signing, setSigning] = useState<Signing | null>(null)
  const [toDelete, setToDelete] = useState<BridgeAccount | null>(null)
  const [refreshingAll, setRefreshingAll] = useState(false)
  const [refreshing, setRefreshing] = useState<string[]>([])
  const [stale, setStale] = useState(false)
  const signingRef = useRef<Signing | null>(null)
  const mounted = useRef(true)
  const autoBusy = useRef(false)
  const loadSeq = useRef(0)

  /** Loads the list. A failed reload keeps what is on screen and says why; a newer load wins. */
  const load = useCallback(async () => {
    const seq = ++loadSeq.current
    try {
      const list = await listBridgeAccounts()
      if (seq !== loadSeq.current) return
      setAccounts(list)
      setError("")
    } catch (e) {
      if (seq !== loadSeq.current) return
      // e.g. 503 "The Antigravity bridge is not running."
      setError((e as Error).message)
    }
    setNow(new Date())
  }, [])

  /** Live quota needs the refresh call; the list alone is the bridge's cached view. A failed automatic
   * refresh still loads the cached list and shows a quiet line. */
  const autoRefresh = useCallback(async () => {
    if (autoBusy.current || signingRef.current) return
    autoBusy.current = true
    try {
      await refreshBridgeAccounts({ auto: true })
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
      loadSeq.current++ // ignore loads still in flight after unmount
      clearInterval(t)
      if (signingRef.current) cancelSigning(signingRef.current)
    }
  }, [autoRefresh])

  /** Runs fn, reports the outcome, reloads. Resolves false when fn failed. */
  async function act(fn: () => Promise<unknown>, okMsg: string): Promise<boolean> {
    try {
      await fn()
      if (!mounted.current) return true
      toast.success(okMsg)
      await load()
      return true
    } catch (e) {
      // A cancelled sign-in, or one cut short by leaving the page, is not an error.
      if (isAbort(e) || !mounted.current) return false
      toast.error((e as Error).message)
      return false
    }
  }

  /** A sign-in waits for the user in the browser and can take minutes; Cancel aborts the wait and frees
   * the server's slot. */
  async function signIn(id: string, opts: { label?: string; account?: string }, okMsg: string): Promise<boolean> {
    const s: Signing = { id, controller: new AbortController() }
    signingRef.current = s
    setSigning(s)
    try {
      return await act(async () => {
        s.login = await startBridgeLogin(opts)
        if (s.controller.signal.aborted) {
          cancelSigning(s)
          throw new DOMException("aborted", "AbortError")
        }
        if (mounted.current) setSigning({ ...s })
        return waitBridgeLogin(s.login.id, s.controller.signal)
      }, okMsg)
    } finally {
      const cancelled = s.controller.signal.aborted && mounted.current
      signingRef.current = null
      if (mounted.current) setSigning(null)
      if (cancelled) {
        toast.message("Sign-in cancelled.")
        await load()
      }
    }
  }

  async function add() {
    const name = label.trim()
    if (!name) return
    if (await signIn("", { label: name }, "Account added.")) setLabel("")
  }

  async function refreshAll() {
    setRefreshingAll(true)
    if (await act(() => refreshBridgeAccounts(), "Quota refreshed.")) setStale(false)
    setRefreshingAll(false)
  }

  async function refreshOne(a: BridgeAccount) {
    setRefreshing((r) => [...r, a.id])
    await act(() => refreshBridgeAccount(a.id), `${a.label} refreshed.`)
    setRefreshing((r) => r.filter((x) => x !== a.id))
  }

  const ids = (accounts ?? []).map((a) => a.id)
  const busy = !!signing

  return (
    <div data-ui className="mx-auto max-w-4xl space-y-4">
      <PageHeader
        title="Quota"
        description="Google accounts the Antigravity agent rotates through, and how much of their quota is left. When an account runs out, the next one in the list takes over."
        actions={
          <Button variant="outline" disabled={refreshingAll || busy || !accounts?.length} onClick={refreshAll}>
            Refresh all
          </Button>
        }
      />
      {stale && !error && <p className="text-xs text-muted-foreground">Could not refresh quota just now.</p>}
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {!accounts && !error && <Skeleton className="h-40 w-full rounded-xl" />}
      {accounts && accounts.length === 0 && (
        <EmptyState
          icon={PersonIcon}
          title="No Google accounts yet"
          description="Add an account below and sign in with Google to give the Antigravity agent some quota."
        />
      )}
      {accounts && accounts.length > 0 && (
        <div className="grid gap-4">
          {accounts.map((a, i) => (
            <QuotaAccountCard
              key={a.id}
              account={a}
              index={i}
              count={accounts.length}
              now={now}
              busy={busy}
              refreshing={refreshing.includes(a.id)}
              signing={
                signing?.id === a.id && signing.login ? (
                  <LoginPanel login={signing.login} onCancel={() => cancelSigning(signing)} />
                ) : undefined
              }
              onToggle={(on) => act(() => setBridgeAccountEnabled(a.id, on), on ? `${a.label} turned on.` : `${a.label} turned off.`)}
              onRefresh={() => refreshOne(a)}
              onDelete={() => setToDelete(a)}
              onMove={(dir) => act(() => reorderBridgeAccounts(moveId(ids, a.id, dir)), "Order saved.")}
              onRename={(v) => act(() => renameBridgeAccount(a.id, v), "Account renamed.")}
              onSignIn={() => signIn(a.id, { account: a.id }, "Signed in again.")}
            />
          ))}
        </div>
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
            className="h-9 w-56 max-w-full"
            maxLength={60}
            value={label}
            onChange={(ev) => setLabel(ev.target.value)}
            placeholder="Label"
            aria-label="Google account label"
            disabled={busy}
          />
          <Button type="submit" disabled={!label.trim() || busy}>
            Add account
          </Button>
        </form>
      )}
      {accounts && signing?.id === "" && signing.login && (
        <LoginPanel login={signing.login} onCancel={() => cancelSigning(signing)} />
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
    </div>
  )
}
