import { useCallback, useEffect, useState } from "react"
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

const PROVIDERS = [
  { id: "gemini", label: "Gemini" },
  { id: "elevenlabs", label: "ElevenLabs" },
  { id: "openai", label: "OpenAI" },
]

function Credentials() {
  const [creds, setCreds] = useState<CredentialStatus[]>([])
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

  async function act(fn: () => Promise<void>, provider: string) {
    setError("")
    try {
      await fn()
      setValues((v) => ({ ...v, [provider]: "" })) // nilai tidak disimpan di UI setelah dikirim
      await load()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  return (
    <section>
      <h2>Kunci layanan</h2>
      {error && <div className="error">{error}</div>}
      <ul className="list">
        {PROVIDERS.map((p) => {
          const c = creds.find((x) => x.provider === p.id)
          return (
            <li key={p.id}>
              <span>
                <b>{p.label}</b> <span className={c?.set ? "ok" : "warn"}>{c?.set ? "sudah diisi" : "belum diisi"}</span>
              </span>
              <span className="row">
                <input
                  type="password"
                  autoComplete="off"
                  value={values[p.id] ?? ""}
                  onChange={(e) => setValues((v) => ({ ...v, [p.id]: e.target.value }))}
                  placeholder={c?.set ? "Ganti kunci" : "Tempel kunci"}
                  aria-label={`Kunci ${p.label}`}
                />
                <button disabled={!(values[p.id] ?? "").trim()} onClick={() => act(() => saveCredential(p.id, (values[p.id] ?? "").trim()), p.id)}>
                  Simpan
                </button>
                <button disabled={!c?.set} onClick={() => act(() => deleteCredential(p.id), p.id)}>
                  Hapus
                </button>
              </span>
            </li>
          )
        })}
      </ul>
      <p className="muted">Kunci disimpan terenkripsi dan tidak pernah ditampilkan kembali.</p>
    </section>
  )
}

const NEW_ENGINE: ImageEngine = { id: "", name: "", kind: "api", provider: "gemini", model: "", command: "", baseUrl: "", isDefault: false }

function ImageEngines() {
  const [engines, setEngines] = useState<ImageEngine[]>([])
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

  async function act(fn: () => Promise<void>) {
    setError("")
    try {
      await fn()
      await load()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  return (
    <section>
      <div className="board-head">
        <h2>Mesin gambar</h2>
        <button
          onClick={() => {
            setEdit({ ...NEW_ENGINE })
            setIsNew(true)
          }}
        >
          Mesin baru
        </button>
      </div>
      {error && <div className="error">{error}</div>}
      <ul className="list">
        {engines.map((en) => (
          <li key={en.id}>
            <span>
              <b>{en.name}</b> <span className="muted">· {en.kind}{en.provider && ` · ${en.provider}`}{en.model && ` · ${en.model}`}{en.baseUrl && ` · ${en.baseUrl}`}</span>{" "}
              {en.isDefault && <span className="badge state-done">default</span>}
            </span>
            <span className="row">
              {!en.isDefault && <button onClick={() => act(() => setDefaultImageEngine(en.id))}>Jadikan default</button>}
              <button
                onClick={() => {
                  setEdit(en)
                  setIsNew(false)
                }}
              >
                Ubah
              </button>
              <button disabled={en.isDefault} onClick={() => act(() => deleteImageEngine(en.id))}>
                Hapus
              </button>
            </span>
          </li>
        ))}
        {engines.length === 0 && <li className="muted">Belum ada mesin gambar.</li>}
      </ul>
      {edit && (
        <form
          className="form wide"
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
            })
          }}
        >
          <h3>{isNew ? "Mesin gambar baru" : `Ubah ${edit.name}`}</h3>
          <label>
            Nama
            <input value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} required />
          </label>
          <label>
            Jenis
            <select value={edit.kind} onChange={(e) => {
                const kind = e.target.value as "api" | "cli"
                setEdit(
                  kind === "cli"
                    ? { ...edit, kind, provider: "", model: "", baseUrl: "" }
                    : { ...edit, kind, command: "", provider: edit.provider || "gemini" },
                )
              }}>
              <option value="api">api</option>
              <option value="cli">cli</option>
            </select>
          </label>
          {edit.kind === "api" ? (
            <>
              <label>
                Provider
                <select value={edit.provider} onChange={(e) => setEdit({ ...edit, provider: e.target.value, baseUrl: e.target.value === "openai" ? edit.baseUrl : "" })}>
                  <option value="gemini">gemini</option>
                  <option value="openai">openai</option>
                </select>
              </label>
              {edit.provider === "openai" && (
                <label>
                  Base URL
                  <input value={edit.baseUrl} onChange={(e) => setEdit({ ...edit, baseUrl: e.target.value })} placeholder="http://127.0.0.1:20133" />
                  <span className="muted">kosong = https://api.openai.com; untuk bridge lokal mis. http://127.0.0.1:20133</span>
                </label>
              )}
              <label>
                Model
                <input value={edit.model} onChange={(e) => setEdit({ ...edit, model: e.target.value })} />
              </label>
            </>
          ) : (
            <label>
              Template perintah
              <textarea
                className="mono"
                rows={5}
                value={edit.command}
                onChange={(e) => setEdit({ ...edit, command: e.target.value })}
                placeholder='codex exec ... "{prompt}" ... {out}'
              />
              <span className="muted">Placeholder: {"{prompt} {size} {out} {dir} {refs_flags}"}</span>
            </label>
          )}
          <div className="row">
            <button type="submit">Simpan</button>
            <button type="button" onClick={() => setEdit(null)}>
              Batal
            </button>
          </div>
        </form>
      )}
    </section>
  )
}

function Voice() {
  const [voice, setVoice] = useState("")
  const [model, setModel] = useState("")
  const [sttModel, setSttModel] = useState("")
  const [error, setError] = useState("")
  const [info, setInfo] = useState("")
  useEffect(() => {
    getSettings()
      .then((s) => {
        setVoice(s["tts.voice"] ?? "")
        setModel(s["tts.model"] ?? "")
        setSttModel(s["stt.model"] ?? "")
      })
      .catch((e) => setError((e as Error).message))
  }, [])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setInfo("")
    try {
      await saveSettings({ "tts.voice": voice.trim(), "tts.model": model.trim(), "stt.model": sttModel.trim() })
      setInfo("Pengaturan disimpan.")
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <section>
      <h2>Suara narasi</h2>
      {error && <div className="error">{error}</div>}
      {info && <div className="ok">{info}</div>}
      <form className="form" onSubmit={submit}>
        <label>
          Voice default (ID)
          <input value={voice} onChange={(e) => setVoice(e.target.value)} />
        </label>
        <label>
          Model TTS
          <input value={model} onChange={(e) => setModel(e.target.value)} placeholder="eleven_multilingual_v2" />
        </label>
        <label>
          Model transkripsi
          <input value={sttModel} onChange={(e) => setSttModel(e.target.value)} placeholder="scribe_v2" />
        </label>
        <button type="submit">Simpan</button>
      </form>
    </section>
  )
}

export default function ToolSettings() {
  return (
    <>
      <Credentials />
      <ImageEngines />
      <Voice />
    </>
  )
}
