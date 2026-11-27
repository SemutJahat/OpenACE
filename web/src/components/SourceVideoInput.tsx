import { useEffect, useRef, useState } from "react"
import { Cross2Icon } from "@radix-ui/react-icons"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { checkSourceVideo, MAX_SOURCE_VIDEOS, uploadSourceVideo, type UploadedVideo } from "../api"

export interface SourceVideoItem {
  key: number
  name: string
  percent: number
  /** Set once the upload finishes. */
  done?: UploadedVideo
  error?: string
}

export const countable = (items: SourceVideoItem[]) => items.filter((i) => !i.error).length

/** List of reference videos: each file uploads on its own. `onChange` reports the ready tokens and whether an upload is still running. */
export default function SourceVideoInput({
  onChange,
  max = MAX_SOURCE_VIDEOS,
}: {
  onChange: (tokens: string[], busy: boolean) => void
  max?: number
}) {
  const [items, setItems] = useState<SourceVideoItem[]>([])
  const [error, setError] = useState("")
  const ref = useRef<HTMLInputElement>(null)
  const seq = useRef(0)
  const live = useRef<SourceVideoItem[]>([])
  const aborts = useRef(new Map<number, AbortController>())
  const mounted = useRef(true)

  // Unmounting (e.g. the dialog closes) cancels the uploads still running.
  useEffect(() => {
    mounted.current = true
    const running = aborts.current
    return () => {
      mounted.current = false
      for (const ac of running.values()) ac.abort()
      running.clear()
    }
  }, [])

  const apply = (next: SourceVideoItem[]) => {
    if (!mounted.current) return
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
      const msg = checkSourceVideo(f, countable(live.current), max)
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
    <div className="grid gap-2">
      <Label htmlFor="source-video-file">Reference videos (files, max {max}, ≤ 500 MB)</Label>
      <Input
        id="source-video-file"
        ref={ref}
        type="file"
        multiple
        accept="video/mp4,video/quicktime,video/webm"
        disabled={countable(items) >= max}
        onChange={(e) => pick(e.target.files)}
      />
      {error && <p className="text-sm text-destructive">{error}</p>}
      {items.length > 0 && (
        <ul className="grid gap-1.5">
          {items.map((i) => (
            <li key={i.key} className="flex items-center gap-2 rounded-md border px-2.5 py-1.5 text-sm">
              <span className="min-w-0 flex-1 truncate">{i.name}</span>
              {i.error ? (
                <span className="text-xs text-destructive">{i.error}</span>
              ) : i.done ? (
                <span className="text-xs text-emerald-400">ready</span>
              ) : (
                <span className="text-xs text-muted-foreground">uploading {i.percent}%</span>
              )}
              <Button
                type="button"
                variant="ghost"
                size="xs"
                aria-label={`Delete ${i.name}`}
                onClick={() => {
                  aborts.current.get(i.key)?.abort()
                  apply(live.current.filter((x) => x.key !== i.key))
                }}
              >
                <Cross2Icon />
                Delete
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
