import { useEffect, useState } from "react"
import { listTTSVoices, type TTSVoice } from "@/api"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { voiceGroups, voiceLabel } from "@/voices"

// Radix Select has no empty-string item value, so the default voice uses a sentinel.
const DEFAULT_VOICE = "__default"

interface Props {
  value: string
  onChange: (v: string) => void
  allowDefault?: boolean
  // emptyLabel adds a first item with this label that clears the voice.
  emptyLabel?: string
  id?: string
}

export function VoicePicker({ value, onChange, allowDefault, emptyLabel, id }: Props) {
  const empty = emptyLabel ?? (allowDefault ? "(suara default)" : "")
  const [voices, setVoices] = useState<TTSVoice[]>([])
  const [eleven, setEleven] = useState<"ok" | "nokey" | "failed">("ok")
  const [loadFailed, setLoadFailed] = useState(false)

  useEffect(() => {
    let live = true
    listTTSVoices()
      .then((r) => {
        if (!live) return
        setVoices(r?.voices ?? [])
        setEleven(r?.elevenlabs ?? "ok")
      })
      .catch(() => live && setLoadFailed(true))
    return () => {
      live = false
    }
  }, [])

  const groups = voiceGroups(voices)
  const listed = [...groups.gemini, ...groups.elevenlabs].some(
    (o) => o.value === value,
  )

  return (
    <div className="grid gap-1.5">
      <Select
        value={value || (empty ? DEFAULT_VOICE : "")}
        onValueChange={(v) => onChange(v === DEFAULT_VOICE ? "" : v)}
      >
        <SelectTrigger id={id} className="w-full" aria-label="Suara">
          <SelectValue placeholder="Pilih suara">
            {voiceLabel(value, voices, empty) || undefined}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {empty && <SelectItem value={DEFAULT_VOICE}>{empty}</SelectItem>}
          {value && !listed && <SelectItem value={value}>{value}</SelectItem>}
          {groups.gemini.length > 0 && (
            <SelectGroup>
              <SelectLabel>Gemini</SelectLabel>
              {groups.gemini.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectGroup>
          )}
          {groups.elevenlabs.length > 0 && (
            <SelectGroup>
              <SelectLabel>ElevenLabs</SelectLabel>
              {groups.elevenlabs.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectGroup>
          )}
        </SelectContent>
      </Select>
      {loadFailed && (
        <p className="text-xs text-muted-foreground">
          Daftar suara gagal dimuat; suara yang tersimpan tetap dipakai.
        </p>
      )}
      {!loadFailed && eleven === "nokey" && (
        <p className="text-xs text-muted-foreground">
          Isi kunci ElevenLabs di halaman Agent
        </p>
      )}
      {!loadFailed && eleven === "failed" && (
        <p className="text-xs text-muted-foreground">
          Daftar suara ElevenLabs gagal dimuat; suara yang tersimpan tetap
          dipakai.
        </p>
      )}
    </div>
  )
}
