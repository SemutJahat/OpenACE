import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { ChevronDownIcon, ChevronRightIcon, MagicWandIcon, PlusIcon, TrashIcon } from "@radix-ui/react-icons"
import {
  createPersona,
  deletePersona,
  httpStatus,
  listTTSVoices,
  personaLogoURL,
  updatePersona,
  uploadPersonaLogo,
  type Persona,
  type PersonaIdentity,
  type TTSVoice,
} from "../../api"
import { applySectionExample, normalizeHex, normalizeIdentity, PERSONA_SECTIONS, validatePersona, type PersonaField } from "../../persona"
import { isInsideTerminal } from "../../sheetGuards"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Textarea } from "@/components/ui/textarea"

const MAX_COLORS = 12
const MAX_LOGO = 5 * 1024 * 1024
const LOGO_EXT = ["png", "jpg", "jpeg", "svg", "webp"]

export interface PersonaDraft {
  name: string
  description: string
  identity: Partial<PersonaIdentity>
}

export interface PersonaEditorProps {
  persona?: Persona
  initial?: PersonaDraft
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}

type TextKey = Exclude<keyof PersonaIdentity, "colors" | "fonts">

// Radix Select has no empty-string item value, so the default voice uses a sentinel.
const DEFAULT_VOICE = "__default"

function Form({ persona, initial, onClose, onSaved }: { persona?: Persona; initial?: PersonaDraft; onClose: () => void; onSaved: () => void }) {
  const src = persona ?? initial
  const [name, setName] = useState(src?.name ?? "")
  const [description, setDescription] = useState(src?.description ?? "")
  const [identity, setIdentity] = useState<PersonaIdentity>(() => normalizeIdentity(src?.identity))
  const [openSec, setOpenSec] = useState<Record<string, boolean>>({ [PERSONA_SECTIONS[0].id]: true })
  const [logo, setLogo] = useState<File | null>(null)
  const [logoError, setLogoError] = useState("")
  const [preview, setPreview] = useState("")
  const [tried, setTried] = useState(false)
  const [saving, setSaving] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [voices, setVoices] = useState<TTSVoice[]>([])
  // "nokey": the server answered 400 (no ElevenLabs key); "failed": any other error.
  const [voicesError, setVoicesError] = useState<"" | "nokey" | "failed">("")

  useEffect(() => {
    let live = true
    listTTSVoices()
      .then((v) => live && setVoices(v ?? []))
      .catch((e) => {
        if (!live) return
        // A missing key is explained inline; other failures get a toast and
        // keep the select usable with the saved value.
        if (httpStatus(e) === 400) {
          setVoicesError("nokey")
        } else {
          setVoicesError("failed")
          toast.error((e as Error).message)
        }
      })
    return () => {
      live = false
    }
  }, [])

  useEffect(() => {
    if (!logo) {
      setPreview("")
      return
    }
    const u = URL.createObjectURL(logo)
    setPreview(u)
    return () => URL.revokeObjectURL(u)
  }, [logo])

  const errors = useMemo(() => validatePersona({ name, identity }), [name, identity])
  const hasErrors = Object.keys(errors).length > 0
  const logoSrc = preview || (persona?.logo ? personaLogoURL(persona.id, persona.updatedAt) : "")

  const fillExample = (sectionId: string) => {
    const r = applySectionExample({ name, description, identity }, sectionId)
    setName(r.name)
    setDescription(r.description)
    setIdentity(r.identity)
  }
  const setText = (k: TextKey, v: string) => setIdentity((i) => ({ ...i, [k]: v }))
  const setColor = (idx: number, patch: Partial<PersonaIdentity["colors"][number]>) =>
    setIdentity((i) => ({ ...i, colors: i.colors.map((c, j) => (j === idx ? { ...c, ...patch } : c)) }))

  function pickLogo(f: File | undefined) {
    if (!f) return
    const ext = f.name.split(".").pop()?.toLowerCase() ?? ""
    if (!LOGO_EXT.includes(ext)) {
      setLogoError("Format logo harus PNG, JPG, SVG, atau WebP")
      toast.error("Format logo harus PNG, JPG, SVG, atau WebP")
      return
    }
    if (f.size > MAX_LOGO) {
      setLogoError("Ukuran logo maksimal 5 MB")
      toast.error("Ukuran logo maksimal 5 MB")
      return
    }
    setLogoError("")
    setLogo(f)
  }

  async function save() {
    setTried(true)
    if (hasErrors) {
      toast.error("Periksa isian yang masih salah")
      return
    }
    setSaving(true)
    const colors = identity.colors.map((c) => ({ ...c, hex: normalizeHex(c.hex) ?? c.hex }))
    const input = { name: name.trim(), description, identity: { ...identity, colors } }
    let saved: Persona
    try {
      saved = persona ? await updatePersona(persona.id, input) : await createPersona(input)
    } catch (e) {
      toast.error((e as Error).message)
      setSaving(false)
      return
    }
    if (logo) {
      try {
        await uploadPersonaLogo(saved.id, logo)
      } catch (e) {
        toast.error(`Persona tersimpan, tetapi logo gagal diunggah: ${(e as Error).message}`)
        setSaving(false)
        onSaved()
        onClose()
        return
      }
    }
    toast.success("Persona tersimpan")
    setSaving(false)
    onSaved()
    onClose()
  }

  function renderField(f: PersonaField) {
    const id = `pf-${f.key}`
    let value = ""
    let onChange: (v: string) => void
    if (f.key === "name") {
      value = name
      onChange = setName
    } else if (f.key === "description") {
      value = description
      onChange = setDescription
    } else {
      value = identity[f.key as TextKey] as string
      onChange = (v) => setText(f.key as TextKey, v)
    }
    if (f.key === "colors") return renderColors(f)
    if (f.key === "fonts") return renderFonts(f)
    return (
      <div key={f.key} className="grid gap-1.5">
        <Label htmlFor={id}>{f.label}</Label>
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {f.hint}
        </p>
        {f.multiline ? (
          <Textarea id={id} aria-describedby={`${id}-hint`} rows={3} value={value} placeholder={f.example} onChange={(e) => onChange(e.target.value)} />
        ) : (
          <Input id={id} aria-describedby={`${id}-hint`} value={value} placeholder={f.example} onChange={(e) => onChange(e.target.value)} aria-invalid={f.key === "name" && tried && !!errors.name} />
        )}
        {f.key === "name" && tried && errors.name && <p className="text-xs text-destructive">{errors.name}</p>}
      </div>
    )
  }

  function renderVoice() {
    const cur = identity.voice
    const listed = voices.some((v) => v.id === cur)
    return (
      <div key="voice" className="grid gap-1.5">
        <Label htmlFor="pf-voice">Suara</Label>
        <p className="text-xs text-muted-foreground">Suara narasi untuk video persona ini.</p>
        <Select value={cur || DEFAULT_VOICE} onValueChange={(v) => setText("voice", v === DEFAULT_VOICE ? "" : v)} disabled={voicesError === "nokey"}>
          <SelectTrigger id="pf-voice" className="w-full" aria-label="Suara">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={DEFAULT_VOICE}>(suara default)</SelectItem>
            {cur && !listed && <SelectItem value={cur}>{cur}</SelectItem>}
            {voices.map((v) => (
              <SelectItem key={v.id} value={v.id}>
                {v.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {voicesError === "nokey" && <p className="text-xs text-muted-foreground">Isi kunci ElevenLabs di halaman Agent</p>}
        {voicesError === "failed" && <p className="text-xs text-muted-foreground">Daftar suara gagal dimuat; suara yang tersimpan tetap dipakai.</p>}
      </div>
    )
  }

  function renderColors(f: PersonaField) {
    return (
      <div key="colors" className="grid gap-1.5">
        <Label>{f.label}</Label>
        <p className="text-xs text-muted-foreground">{f.hint}</p>
        <div className="grid gap-2">
          {identity.colors.map((c, idx) => {
            const hex = normalizeHex(c.hex)
            const err = errors[`colors.${idx}`]
            return (
              <div key={idx} className="grid gap-1">
                <div className="flex items-center gap-2">
                  <span
                    className="size-8 shrink-0 rounded-md border"
                    style={hex ? { backgroundColor: hex } : undefined}
                    aria-hidden
                  />
                  <Input aria-label={`Nama warna ${idx + 1}`} placeholder="Cokelat Espresso" value={c.name} onChange={(e) => setColor(idx, { name: e.target.value })} className="min-w-0 flex-1" />
                  <Input aria-label={`Hex warna ${idx + 1}`} placeholder="#4B2E1E" value={c.hex} onChange={(e) => setColor(idx, { hex: e.target.value })} className="w-28 font-mono" aria-invalid={!!err} />
                  <Input aria-label={`Peran warna ${idx + 1}`} placeholder="utama" value={c.role} onChange={(e) => setColor(idx, { role: e.target.value })} className="w-28" />
                  <Button type="button" variant="ghost" size="icon" aria-label={`Hapus warna ${idx + 1}`} onClick={() => setIdentity((i) => ({ ...i, colors: i.colors.filter((_, j) => j !== idx) }))}>
                    <TrashIcon />
                  </Button>
                </div>
                {err && <p className="text-xs text-destructive">{err}</p>}
              </div>
            )
          })}
        </div>
        <div>
          <Button type="button" variant="outline" size="sm" disabled={identity.colors.length >= MAX_COLORS} onClick={() => setIdentity((i) => ({ ...i, colors: [...i.colors, { name: "", hex: "", role: "" }] }))}>
            <PlusIcon />
            Tambah warna
          </Button>
          {identity.colors.length >= MAX_COLORS && <span className="ml-2 text-xs text-muted-foreground">Maksimal {MAX_COLORS} warna</span>}
        </div>
      </div>
    )
  }

  function renderFonts(f: PersonaField) {
    return (
      <div key="fonts" className="grid gap-1.5">
        <Label>{f.label}</Label>
        <p className="text-xs text-muted-foreground">{f.hint}</p>
        <div className="grid gap-2 sm:grid-cols-2">
          <Input aria-label="Font judul" placeholder="Poppins Bold" value={identity.fonts.heading} onChange={(e) => setIdentity((i) => ({ ...i, fonts: { ...i.fonts, heading: e.target.value } }))} />
          <Input aria-label="Font isi" placeholder="Inter Regular" value={identity.fonts.body} onChange={(e) => setIdentity((i) => ({ ...i, fonts: { ...i.fonts, body: e.target.value } }))} />
        </div>
      </div>
    )
  }

  return (
    <>
      <SheetHeader className="gap-1 border-b p-4 pr-12">
        <SheetTitle className="truncate text-lg">{persona ? persona.name : "Persona baru"}</SheetTitle>
        <SheetDescription>Identitas brand yang dibaca agent saat membuat konten.</SheetDescription>
      </SheetHeader>
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className="grid gap-3">
          {PERSONA_SECTIONS.map((sec) => {
            const isOpen = !!openSec[sec.id]
            return (
              <section key={sec.id} className="rounded-xl border">
                <div className="flex items-center justify-between gap-2 p-1 pr-3">
                  <button
                    type="button"
                    aria-expanded={isOpen}
                    aria-controls={`sec-${sec.id}`}
                    onClick={() => setOpenSec((o) => ({ ...o, [sec.id]: !o[sec.id] }))}
                    className="flex flex-1 items-center gap-2 rounded-lg px-3 py-2 text-left text-sm font-medium hover:bg-accent/40 focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    {isOpen ? <ChevronDownIcon aria-hidden /> : <ChevronRightIcon aria-hidden />}
                    {sec.title}
                  </button>
                  <Button type="button" variant="ghost" size="sm" onClick={() => fillExample(sec.id)}>
                    <MagicWandIcon />
                    Pakai contoh
                  </Button>
                </div>
                {isOpen && (
                  <div id={`sec-${sec.id}`} className="grid gap-4 border-t p-4">
                    {sec.id === "dasar" && (
                      <div className="grid gap-1.5">
                        <Label htmlFor="pf-logo">Logo</Label>
                        <p className="text-xs text-muted-foreground">PNG, JPG, SVG, atau WebP, maksimal 5 MB.</p>
                        <div className="flex items-center gap-3">
                          <div className="flex size-16 shrink-0 items-center justify-center overflow-hidden rounded-lg border bg-muted/40">
                            {logoSrc ? <img src={logoSrc} alt="Pratinjau logo" className="size-full object-contain" /> : <span className="text-xs text-muted-foreground">Logo</span>}
                          </div>
                          <Input id="pf-logo" type="file" accept=".png,.jpg,.jpeg,.svg,.webp" onChange={(e) => { pickLogo(e.target.files?.[0]); e.target.value = "" }} />
                        </div>
                        {logoError && <p className="text-xs text-destructive">{logoError}</p>}
                      </div>
                    )}
                    {sec.fields.map(renderField)}
                    {sec.id === "dasar" && renderVoice()}
                  </div>
                )}
              </section>
            )
          })}
        </div>
      </div>
      <div className="flex justify-between gap-2 border-t p-4">
        {persona ? (
          <Button type="button" variant="destructive" onClick={() => setConfirm(true)} disabled={saving}>
            Hapus
          </Button>
        ) : (
          <span />
        )}
        <Button type="button" onClick={save} disabled={saving || (tried && hasErrors)}>
          {saving ? "Menyimpan..." : "Simpan"}
        </Button>
      </div>
      {persona && (
        <ConfirmDialog
          open={confirm}
          onOpenChange={setConfirm}
          title="Hapus persona ini?"
          description={`"${persona.name}" akan dihapus permanen.`}
          confirmLabel="Hapus"
          destructive
          onConfirm={async () => {
            try {
              await deletePersona(persona.id)
            } catch (e) {
              toast.error((e as Error).message)
              throw e
            }
            toast.success("Persona dihapus")
            onSaved()
            onClose()
          }}
        />
      )}
    </>
  )
}

export default function PersonaEditor({ persona, initial, open, onOpenChange, onSaved }: PersonaEditorProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        data-ui
        className="w-full gap-0 p-0 sm:max-w-3xl"
        onEscapeKeyDown={(e) => {
          if (isInsideTerminal(e.target)) e.preventDefault()
        }}
      >
        {open && <Form key={persona?.id ?? "new"} persona={persona} initial={initial} onClose={() => onOpenChange(false)} onSaved={onSaved} />}
      </SheetContent>
    </Sheet>
  )
}
