import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { connectYouTube, deleteYouTubeClient, disconnectYouTube, getYouTube, saveYouTubeClient, type YouTubeStatus } from "../api"
import { useEvents } from "../useEvents"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"

export default function YouTubeSettings() {
  const [st, setSt] = useState<YouTubeStatus | null>(null)
  const [clientId, setClientId] = useState("")
  const [secret, setSecret] = useState("")
  const [error, setError] = useState("")
  const [authLink, setAuthLink] = useState("")

  const load = useCallback(async () => {
    try {
      setSt(await getYouTube())
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])
  useEvents((m) => {
    if (m.type === "youtube") setSt(m.data)
  }, load)

  async function act(fn: () => Promise<unknown>, okMsg: string) {
    setError("")
    try {
      await fn()
      toast.success(okMsg)
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
    await load()
  }

  function connect() {
    setError("")
    setAuthLink("")
    // Jendela dibuka langsung di handler klik: Safari memblokir window.open
    // yang baru dipanggil setelah await.
    const w = window.open("", "_blank")
    connectYouTube()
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
        setError((e as Error).message)
        toast.error((e as Error).message)
      })
  }

  const save = () =>
    act(async () => {
      await saveYouTubeClient(clientId.trim(), secret.trim())
      // Dikosongkan hanya kalau tersimpan, supaya galat tidak menghapus isian.
      setClientId("")
      setSecret("")
    }, "Client YouTube disimpan.")

  return (
    <Card>
      <CardHeader>
        <CardTitle>YouTube</CardTitle>
        <CardDescription>Sambungkan kanal YouTube lewat OAuth client milikmu sendiri untuk unggahan otomatis.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          <li>Buka Google Cloud Console, buat proyek, lalu aktifkan YouTube Data API v3.</li>
          <li>Buat OAuth consent screen dan tambahkan akunmu sebagai test user.</li>
          <li>Buat OAuth client dengan tipe Desktop app, lalu tempel Client ID dan Client Secret di bawah.</li>
        </ol>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!st && !error && <Skeleton className="h-5 w-48" />}
        {st && (
          <p className={st.connected ? "text-sm text-emerald-400" : "text-sm text-amber-400"}>
            {st.connected ? `Tersambung ke kanal ${st.channel}` : "Belum tersambung"}
          </p>
        )}
        {st?.clientSet && <p className="text-sm text-muted-foreground">Client ID: {st.clientId}</p>}
        <div className="grid max-w-md gap-4">
          <div className="grid gap-2">
            <Label htmlFor="yt-client-id">Client ID</Label>
            <Input
              id="yt-client-id"
              value={clientId}
              onChange={(e) => setClientId(e.target.value)}
              autoComplete="off"
              placeholder={st?.clientSet ? "Ganti Client ID" : "xxx.apps.googleusercontent.com"}
            />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="yt-client-secret">Client Secret</Label>
            <Input
              id="yt-client-secret"
              type="password"
              autoComplete="off"
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              placeholder={st?.clientSet ? "Ganti secret" : "Tempel secret"}
            />
          </div>
          <div className="flex flex-wrap gap-2">
            <Button disabled={!clientId.trim() || !secret.trim()} onClick={save}>
              Simpan
            </Button>
            <Button variant="outline" disabled={!st?.clientSet} onClick={() => act(deleteYouTubeClient, "Client YouTube dihapus.")}>
              Hapus
            </Button>
            <Button variant="secondary" disabled={!st?.clientSet || st.connected} onClick={connect}>
              Sambungkan
            </Button>
            <Button variant="outline" disabled={!st?.connected} onClick={() => act(disconnectYouTube, "YouTube diputuskan.")}>
              Putuskan
            </Button>
          </div>
          {authLink && !st?.connected && (
            <a className="text-sm text-primary underline underline-offset-4" href={authLink} target="_blank" rel="noopener noreferrer">
              Buka halaman izin Google
            </a>
          )}
        </div>
        <p className="text-xs text-muted-foreground">Consent screen dalam mode Testing membuat sambungan kedaluwarsa setelah 7 hari.</p>
      </CardContent>
    </Card>
  )
}
