import { VoicePicker } from "@/components/VoicePicker"
import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { newId } from "../ids"
import {
  deleteCredential,
  deleteImageEngine,
  getSettings,
  listCredentials,
  listImageEngines,
  saveCredential,
  saveImageEngine,
  saveSettings,
  setDefaultImageEngine,
  type CredentialStatus,
  type ImageEngine,
} from "../api"
import { EmptyState } from "@/components/app/EmptyState"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { ImageIcon, PlusIcon } from "@radix-ui/react-icons"
import { readyBadge, TONE_BADGE } from "../statusMeta"

const PROVIDERS = [
  { id: "gemini", label: "Gemini" },
  { id: "elevenlabs", label: "ElevenLabs" },
  { id: "openai", label: "OpenAI" },
]

function ErrorAlert({ message }: { message: string }) {
  if (!message) return null
  return (
    <Alert variant="destructive">
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}

function fmtTime(s: string) {
  const d = new Date(s)
  return Number.isNaN(d.getTime()) ? s : d.toLocaleString("id-ID")
}

export function Credentials() {
  const [creds, setCreds] = useState<CredentialStatus[] | null>(null)
  const [values, setValues] = useState<Record<string, string>>({})
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    try {
      setCreds(await listCredentials())
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  async function act(fn: () => Promise<void>, provider: string, okMsg: string) {
    setError("")
    try {
      await fn()
      setValues((v) => ({ ...v, [provider]: "" })) // nilai tidak disimpan di UI setelah dikirim
      toast.success(okMsg)
      await load()
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Kunci layanan</CardTitle>
        <CardDescription>Kunci disimpan terenkripsi dan tidak pernah ditampilkan kembali.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ErrorAlert message={error} />
        {!creds && !error && <Skeleton className="h-24 w-full" />}
        {creds && (
          <ul className="divide-y rounded-md border">
            {PROVIDERS.map((p) => {
              const c = creds.find((x) => x.provider === p.id)
              const val = values[p.id] ?? ""
              return (
                <li key={p.id} className="flex flex-wrap items-center justify-between gap-3 p-3">
                  <div className="min-w-40 space-y-1">
                    <div className="text-sm font-medium">{p.label}</div>
                    {c?.set ? (
                      <Badge variant="outline" className={readyBadge(true)}>
                        terisi
                      </Badge>
                    ) : (
                      <Badge variant="outline" className={readyBadge(false)}>
                        belum diisi
                      </Badge>
                    )}
                    {c?.set && c.updatedAt && (
                      <div className="text-xs text-muted-foreground">Diperbarui {fmtTime(c.updatedAt)}</div>
                    )}
                  </div>
                  <div className="flex flex-1 flex-wrap items-center justify-end gap-2">
                    <Input
                      type="password"
                      autoComplete="off"
                      className="w-56"
                      value={val}
                      onChange={(e) => setValues((v) => ({ ...v, [p.id]: e.target.value }))}
                      placeholder={c?.set ? "Ganti kunci" : "Tempel kunci"}
                      aria-label={`Kunci ${p.label}`}
                    />
                    <Button
                      disabled={!val.trim()}
                      onClick={() => act(() => saveCredential(p.id, val.trim()), p.id, `Kunci ${p.label} disimpan.`)}
                    >
                      Simpan
                    </Button>
                    <Button
                      variant="outline"
                      disabled={!c?.set}
                      onClick={() => act(() => deleteCredential(p.id), p.id, `Kunci ${p.label} dihapus.`)}
                    >
                      Hapus
                    </Button>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

const NEW_ENGINE: ImageEngine = { id: "", name: "", kind: "api", provider: "gemini", model: "", command: "", baseUrl: "", isDefault: false }

export function ImageEngines() {
  const [engines, setEngines] = useState<ImageEngine[] | null>(null)
  const [edit, setEdit] = useState<ImageEngine | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    try {
      setEngines((await listImageEngines()) ?? [])
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  async function act(fn: () => Promise<void>, okMsg: string) {
    setError("")
    try {
      await fn()
      toast.success(okMsg)
      await load()
    } catch (e) {
      setError((e as Error).message)
      toast.error((e as Error).message)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Mesin gambar</CardTitle>
        <CardDescription>Mesin yang membuat gambar untuk video, lewat API atau perintah CLI.</CardDescription>
        <div data-slot="card-action" className="col-start-2 row-span-2 row-start-1 self-start justify-self-end">
          <Button
            size="sm"
            onClick={() => {
              setEdit({ ...NEW_ENGINE })
              setIsNew(true)
            }}
          >
            <PlusIcon /> Mesin baru
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <ErrorAlert message={error} />
        {!engines && !error && <Skeleton className="h-20 w-full" />}
        {engines && engines.length === 0 && <EmptyState icon={ImageIcon} title="Belum ada mesin gambar." />}
        {engines && engines.length > 0 && (
          <ul className="divide-y rounded-md border">
            {engines.map((en) => (
              <li key={en.id} className="flex flex-wrap items-center justify-between gap-3 p-3">
                <div className="space-y-0.5">
                  <div className="flex items-center gap-2 text-sm">
                    <span className="font-medium">{en.name}</span>
                    {en.isDefault && (
                      <Badge variant="outline" className={TONE_BADGE.success}>
                        default
                      </Badge>
                    )}
                  </div>
                  <div className="text-xs text-muted-foreground">
                    {en.kind}
                    {en.provider && ` · ${en.provider}`}
                    {en.model && ` · ${en.model}`}
                    {en.baseUrl && ` · ${en.baseUrl}`}
                  </div>
                </div>
                <div className="flex flex-wrap gap-2">
                  {!en.isDefault && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => act(() => setDefaultImageEngine(en.id), `${en.name} dijadikan default.`)}
                    >
                      Jadikan default
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      setEdit(en)
                      setIsNew(false)
                    }}
                  >
                    Ubah
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={en.isDefault}
                    onClick={() => act(() => deleteImageEngine(en.id), `${en.name} dihapus.`)}
                  >
                    Hapus
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
        {edit && engines && (
          <form
            className="grid max-w-xl gap-4 rounded-md border p-4"
            onSubmit={(e) => {
              e.preventDefault()
              act(async () => {
                let id = edit.id
                if (isNew) {
                  const n = newId(edit.name, engines.map((x) => x.id))
                  if (n.error) throw new Error(n.error)
                  id = n.id!
                }
                await saveImageEngine({ ...edit, id })
                setEdit(null)
              }, "Mesin gambar disimpan.")
            }}
          >
            <h3 className="text-sm font-semibold">{isNew ? "Mesin gambar baru" : `Ubah ${edit.name}`}</h3>
            <div className="grid gap-2">
              <Label htmlFor="eng-name">Nama</Label>
              <Input id="eng-name" value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} required />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="eng-kind">Jenis</Label>
              <Select
                value={edit.kind}
                onValueChange={(v) => {
                  const kind = v as "api" | "cli"
                  setEdit(
                    kind === "cli"
                      ? { ...edit, kind, provider: "", model: "", baseUrl: "" }
                      : { ...edit, kind, command: "", provider: edit.provider || "gemini" },
                  )
                }}
              >
                <SelectTrigger id="eng-kind" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="api">api</SelectItem>
                  <SelectItem value="cli">cli</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {edit.kind === "api" ? (
              <>
                <div className="grid gap-2">
                  <Label htmlFor="eng-provider">Provider</Label>
                  <Select
                    value={edit.provider}
                    onValueChange={(v) => setEdit({ ...edit, provider: v, baseUrl: v === "openai" ? edit.baseUrl : "" })}
                  >
                    <SelectTrigger id="eng-provider" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="gemini">gemini</SelectItem>
                      <SelectItem value="openai">openai</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                {edit.provider === "openai" && (
                  <div className="grid gap-2">
                    <Label htmlFor="eng-base">Base URL</Label>
                    <Input
                      id="eng-base"
                      value={edit.baseUrl}
                      onChange={(e) => setEdit({ ...edit, baseUrl: e.target.value })}
                      placeholder="http://127.0.0.1:20133"
                    />
                    <p className="text-xs text-muted-foreground">
                      kosong = https://api.openai.com; untuk bridge lokal mis. http://127.0.0.1:20133
                    </p>
                  </div>
                )}
                <div className="grid gap-2">
                  <Label htmlFor="eng-model">Model</Label>
                  <Input id="eng-model" value={edit.model} onChange={(e) => setEdit({ ...edit, model: e.target.value })} />
                </div>
              </>
            ) : (
              <div className="grid gap-2">
                <Label htmlFor="eng-cmd">Template perintah</Label>
                <Textarea
                  id="eng-cmd"
                  className="font-mono"
                  rows={5}
                  value={edit.command}
                  onChange={(e) => setEdit({ ...edit, command: e.target.value })}
                  placeholder='codex exec ... "{prompt}" ... {out}'
                />
                <p className="text-xs text-muted-foreground">Placeholder: {"{prompt} {size} {out} {dir} {refs_flags}"}</p>
              </div>
            )}
            <div className="flex gap-2">
              <Button type="submit">Simpan</Button>
              <Button type="button" variant="outline" onClick={() => setEdit(null)}>
                Batal
              </Button>
            </div>
          </form>
        )}
      </CardContent>
    </Card>
  )
}

export function Voice() {
  const [voice, setVoice] = useState("")
  const [model, setModel] = useState("")
  const [geminiModel, setGeminiModel] = useState("")
  const [sttModel, setSttModel] = useState("")
  const [error, setError] = useState("")
  const [loaded, setLoaded] = useState(false)
  useEffect(() => {
    getSettings()
      .then((s) => {
        setVoice(s["tts.voice"] ?? "")
        setModel(s["tts.model"] ?? "")
        setGeminiModel(s["tts.gemini.model"] ?? "")
        setSttModel(s["stt.model"] ?? "")
      })
      .catch((e) => setError((e as Error).message))
      .finally(() => setLoaded(true))
  }, [])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    try {
      await saveSettings({
        "tts.voice": voice.trim(),
        "tts.model": model.trim(),
        "tts.gemini.model": geminiModel.trim(),
        "stt.model": sttModel.trim(),
      })
      toast.success("Pengaturan disimpan.")
    } catch (err) {
      setError((err as Error).message)
      toast.error((err as Error).message)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Suara narasi</CardTitle>
        <CardDescription>Suara dan model untuk narasi (TTS) serta transkripsi audio.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ErrorAlert message={error} />
        {!loaded ? (
          <Skeleton className="h-32 w-full max-w-md" />
        ) : (
          <form className="grid max-w-md gap-4" onSubmit={submit}>
            <div className="grid gap-2">
              <Label htmlFor="voice-id">Suara default</Label>
              <VoicePicker id="voice-id" value={voice} onChange={setVoice} emptyLabel="(belum dipilih)" />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="voice-tts">Model TTS ElevenLabs</Label>
              <Input id="voice-tts" value={model} onChange={(e) => setModel(e.target.value)} placeholder="eleven_multilingual_v2" />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="voice-gemini">Model TTS Gemini</Label>
              <Input id="voice-gemini" value={geminiModel} onChange={(e) => setGeminiModel(e.target.value)} placeholder="gemini-3.8-flash-tts" />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="voice-stt">Model transkripsi</Label>
              <Input id="voice-stt" value={sttModel} onChange={(e) => setSttModel(e.target.value)} placeholder="scribe_v2" />
            </div>
            <div>
              <Button type="submit">Simpan</Button>
            </div>
          </form>
        )}
      </CardContent>
    </Card>
  )
}

export default function ToolSettings() {
  return (
    <div className="space-y-6">
      <Credentials />
      <ImageEngines />
      <Voice />
    </div>
  )
}
