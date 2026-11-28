import { useState } from "react"
import { cancelBridgeLogin, submitBridgeLoginCode, type BridgeLogin } from "../../api"
import { loginHint } from "../../bridgeAccounts"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"

/** A sign-in in progress: id of the account signing in again, or "" for a new account. login is unset
 * until the server has issued the sign-in. */
export type Signing = { id: string; controller: AbortController; login?: BridgeLogin }

/** Aborts the wait and frees the server's sign-in slot. */
export function cancelSigning(s: Signing) {
  s.controller.abort()
  if (s.login) cancelBridgeLogin(s.login.id).catch(() => {})
}

/** The waiting panel: where to sign in, and a paste box for when the port is busy. */
export function LoginPanel({ login, onCancel }: { login: BridgeLogin; onCancel: () => void }) {
  const [url, setUrl] = useState("")
  const [err, setErr] = useState("")
  const [sending, setSending] = useState(false)
  async function use() {
    setSending(true)
    setErr("")
    try {
      await submitBridgeLoginCode(login.id, url.trim())
      setUrl("")
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setSending(false)
    }
  }
  return (
    <div className="space-y-2 rounded-md border p-2 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <span role="status">Waiting for sign-in in your browser…</span>
        <Button size="sm" type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>
      <p className="text-muted-foreground">{loginHint(login.listening)}</p>
      <a
        className="block text-primary underline underline-offset-4"
        href={login.authUrl}
        target="_blank"
        rel="noreferrer"
      >
        Open the sign-in page
      </a>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(ev) => {
          ev.preventDefault()
          if (url.trim()) use()
        }}
      >
        <Input
          autoComplete="off"
          className="h-8 w-72 max-w-full"
          value={url}
          onChange={(ev) => setUrl(ev.target.value)}
          placeholder="Paste the address you landed on"
          aria-label="Paste the address you landed on"
        />
        <Button size="sm" type="submit" disabled={!url.trim() || sending}>
          Use
        </Button>
      </form>
      {err && <p className="text-destructive">{err}</p>}
    </div>
  )
}
