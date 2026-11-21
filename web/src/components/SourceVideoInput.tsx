import { useRef, useState } from "react"
import { checkSourceVideo, MAX_SOURCE_VIDEOS, uploadSourceVideo, type UploadedVideo } from "../api"

export interface SourceVideoItem {
  key: number
  name: string
  percent: number
  /** Terisi setelah unggahan selesai. */
  done?: UploadedVideo
  error?: string
}

export const countable = (items: SourceVideoItem[]) => items.filter((i) => !i.error).length

/** Daftar video referensi: tiap file diunggah sendiri-sendiri. `onChange` melapor token yang siap dan apakah ada unggahan berjalan. */
export default function SourceVideoInput({ onChange }: { onChange: (tokens: string[], busy: boolean) => void }) {
  const [items, setItems] = useState<SourceVideoItem[]>([])
  const [error, setError] = useState("")
  const ref = useRef<HTMLInputElement>(null)
  const seq = useRef(0)
  const live = useRef<SourceVideoItem[]>([])
  const aborts = useRef(new Map<number, AbortController>())

  const apply = (next: SourceVideoItem[]) => {
    live.current = next
    setItems(next)
    onChange(
      next.filter((i) => i.done).map((i) => i.done!.token),
      next.some((i) => !i.done && !i.error),
    )
  }
  const patch = (key: number, p: Partial<SourceVideoItem>) =>
    apply(live.current.map((i) => (i.key === key ? { ...i, ...p } : i)))

  function pick(files: FileList | null) {
    setError("")
    for (const f of Array.from(files ?? [])) {
      const msg = checkSourceVideo(f, countable(live.current))
      if (msg) {
        setError(`${f.name}: ${msg}`)
        continue
      }
      const key = ++seq.current
      apply([...live.current, { key, name: f.name, percent: 0 }])
      const ac = new AbortController()
      aborts.current.set(key, ac)
      uploadSourceVideo(f, (percent) => patch(key, { percent }), ac.signal)
        .then((done) => patch(key, { done, percent: 100 }))
        .catch((e) => patch(key, { error: (e as Error).message }))
        .finally(() => aborts.current.delete(key))
    }
    if (ref.current) ref.current.value = ""
  }

  return (
    <div className="source-videos">
      <label>
        Video referensi (file, maks {MAX_SOURCE_VIDEOS}, ≤ 500 MB)
        <input
          ref={ref}
          type="file"
          multiple
          accept="video/mp4,video/quicktime,video/webm"
          disabled={countable(items) >= MAX_SOURCE_VIDEOS}
          onChange={(e) => pick(e.target.files)}
        />
      </label>
      {error && <div className="error">{error}</div>}
      <ul className="list-plain">
        {items.map((i) => (
          <li key={i.key}>
            {i.name}{" "}
            {i.error ? (
              <span className="error">{i.error}</span>
            ) : i.done ? (
              <span className="ok">siap</span>
            ) : (
              <span className="muted">mengunggah {i.percent}%</span>
            )}{" "}
            <button type="button" onClick={() => {
                aborts.current.get(i.key)?.abort()
                apply(live.current.filter((x) => x.key !== i.key))
              }}>
              Hapus
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}
