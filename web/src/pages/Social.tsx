import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { PlusIcon } from "@radix-ui/react-icons"
import {
  connectYouTubeChannel,
  deleteSocialAccount,
  listPersonas,
  listSocialAccounts,
  updateSocialAccount,
  type Persona,
  type SocialAccount,
  type SocialPlatform,
  type YouTubeStatus,
} from "../api"
import { groupByPlatform, PLATFORMS } from "../social"
import { useEvents } from "../useEvents"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { PageHeader } from "@/components/app/PageHeader"
import { AddAccountDialog } from "@/components/social/AddAccountDialog"
import { SocialAccountCard } from "@/components/social/SocialAccountCard"
import { YouTubeAppCard } from "@/components/social/YouTubeAppCard"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"

export default function Social() {
  const [accounts, setAccounts] = useState<SocialAccount[] | null>(null)
  const [brands, setBrands] = useState<Persona[]>([])
  const [error, setError] = useState("")
  const [busy, setBusy] = useState<string[]>([])
  const [adding, setAdding] = useState<Exclude<SocialPlatform, "youtube"> | null>(null)
  const [toDelete, setToDelete] = useState<SocialAccount | null>(null)
  const [authLink, setAuthLink] = useState("")
  const [clientSet, setClientSet] = useState(false)
  const loadSeq = useRef(0)

  /** Loads accounts and brands. A failed reload keeps what is on screen and says why; a newer load wins. */
  const load = useCallback(async () => {
    const seq = ++loadSeq.current
    try {
      const [a, b] = await Promise.all([listSocialAccounts(), listPersonas()])
      if (seq !== loadSeq.current) return
      setAccounts(a)
      setBrands(b)
      setError("")
    } catch (e) {
      if (seq === loadSeq.current) setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "social") {
      loadSeq.current++ // an older reload must not overwrite this list
      setAccounts(m.data)
    } else if (m.type === "persona") {
      load()
    }
  }, load)

  const onYouTubeStatus = useCallback((s: YouTubeStatus) => setClientSet(s.clientSet), [])
  const groups = useMemo(() => groupByPlatform(accounts ?? []), [accounts])

  const mark = (id: string, on: boolean) => setBusy((cur) => (on ? [...cur, id] : cur.filter((x) => x !== id)))

  async function setBrand(a: SocialAccount, personaId: string) {
    mark(a.id, true)
    try {
      // PUT replaces every field, so the account's own are sent back.
      await updateSocialAccount(a.id, { name: a.name, handle: a.handle, url: a.url, personaId })
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      mark(a.id, false)
      await load()
    }
  }

  async function remove(a: SocialAccount) {
    try {
      await deleteSocialAccount(a.id)
      toast.success(`${a.name} deleted`)
    } catch (e) {
      toast.error((e as Error).message)
      throw e
    } finally {
      await load()
    }
  }

  function connect(accountId?: string) {
    setAuthLink("")
    // Open the window straight in the click handler: Safari blocks a window.open
    // that is only called after an await.
    const w = window.open("", "_blank")
    connectYouTubeChannel(accountId)
      .then((r) => {
        if (w) {
          w.opener = null
          w.location.href = r.authUrl
        } else {
          setAuthLink(r.authUrl)
        }
      })
      .catch((e) => {
        w?.close()
        toast.error((e as Error).message)
      })
  }

  return (
    <div data-ui className="mx-auto max-w-4xl space-y-6">
      <PageHeader title="Social accounts" description="Connect the accounts productions publish to, and link each to a brand." />
      <YouTubeAppCard onChanged={load} onStatus={onYouTubeStatus} />
      {error && (
        <Alert variant="destructive">
          <AlertDescription className="flex flex-wrap items-center gap-2">
            <span>{error}</span>
            <Button variant="outline" size="xs" onClick={load}>
              Try again
            </Button>
          </AlertDescription>
        </Alert>
      )}
      {authLink && (
        <a className="block text-sm text-primary underline underline-offset-4" href={authLink} target="_blank" rel="noopener noreferrer">
          Open the Google permission page
        </a>
      )}
      {!accounts && !error && (
        <div className="space-y-3" aria-busy="true" aria-label="Loading accounts">
          <Skeleton className="h-24 w-full rounded-xl" />
          <Skeleton className="h-24 w-full rounded-xl" />
        </div>
      )}
      {accounts &&
        PLATFORMS.map((p) => {
          const list = groups[p.id]
          return (
            <section key={p.id} data-platform={p.id} className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-base font-semibold">{p.label}</h2>
                {p.id === "youtube" ? (
                  <Button
                    size="sm"
                    disabled={!clientSet}
                    title={clientSet ? undefined : "Save your YouTube app first."}
                    onClick={() => connect()}
                  >
                    <PlusIcon />
                    Connect channel
                  </Button>
                ) : (
                  <Button size="sm" variant="outline" onClick={() => setAdding(p.id as Exclude<SocialPlatform, "youtube">)}>
                    <PlusIcon />
                    Add account
                  </Button>
                )}
              </div>
              {list.length === 0 && (
                <p className="rounded-xl border border-dashed px-4 py-5 text-center text-sm text-muted-foreground">
                  {p.id === "youtube" ? "No channels connected yet." : `No ${p.label} accounts yet.`}
                </p>
              )}
              <div className="grid gap-3 md:grid-cols-2">
                {list.map((a) => (
                  <SocialAccountCard
                    key={a.id}
                    account={a}
                    brands={brands}
                    busy={busy.includes(a.id)}
                    onBrand={(id) => setBrand(a, id)}
                    onReconnect={() => connect(a.id)}
                    onDelete={() => setToDelete(a)}
                  />
                ))}
              </div>
            </section>
          )
        })}
      <AddAccountDialog
        platform={adding}
        brands={brands}
        onClose={() => {
          setAdding(null)
          load()
        }}
      />
      <ConfirmDialog
        open={toDelete !== null}
        onOpenChange={(o) => !o && setToDelete(null)}
        title={`Delete ${toDelete?.name ?? "this account"}?`}
        description={
          toDelete?.platform === "youtube"
            ? "The channel is disconnected from Google and removed here. Videos already on YouTube stay."
            : "It is removed from OpenACE only."
        }
        confirmLabel="Delete"
        destructive
        onConfirm={() => (toDelete ? remove(toDelete) : undefined)}
      />
    </div>
  )
}
