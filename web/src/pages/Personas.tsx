import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { PersonIcon, PlusIcon } from "@radix-ui/react-icons"
import { getPersona, listPersonas, personaLogoURL, type Persona } from "../api"
import { filledCount, normalizeIdentity, PERSONA_EXAMPLE } from "../persona"
import { useEvents } from "../useEvents"
import PersonaEditor, { type PersonaDraft } from "../components/persona/PersonaEditor"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Skeleton } from "@/components/ui/skeleton"

const initials = (name: string) =>
  name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? "")
    .join("") || "?"

function Logo({ p }: { p: Persona }) {
  const [broken, setBroken] = useState(false)
  return (
    <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-lg border bg-muted/40 text-sm font-medium text-muted-foreground">
      {p.logo && !broken ? (
        <img src={personaLogoURL(p.id, p.updatedAt)} alt="" className="size-full object-contain" onError={() => setBroken(true)} />
      ) : (
        initials(p.name)
      )}
    </div>
  )
}

export default function Personas() {
  const [items, setItems] = useState<Persona[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [editing, setEditing] = useState<Persona | undefined>()
  const [initial, setInitial] = useState<PersonaDraft | undefined>()
  const [editorOpen, setEditorOpen] = useState(false)
  const evTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const seq = useRef(0)

  const load = useCallback(async () => {
    const my = ++seq.current
    try {
      const list = (await listPersonas()) ?? []
      if (my !== seq.current) return
      setItems(list)
      setError("")
    } catch (e) {
      if (my === seq.current) setError((e as Error).message)
    } finally {
      if (my === seq.current) setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])
  useEffect(() => () => clearTimeout(evTimer.current), [])

  useEvents((m) => {
    if (m.type !== "persona") return
    clearTimeout(evTimer.current)
    evTimer.current = setTimeout(load, 500)
  }, load)

  const openNew = (example: boolean) => {
    setEditing(undefined)
    setInitial(example ? PERSONA_EXAMPLE : undefined)
    setEditorOpen(true)
  }
  const openExisting = async (p: Persona) => {
    let fresh = p
    try {
      fresh = await getPersona(p.id)
    } catch (e) {
      toast.error((e as Error).message)
      return
    }
    setInitial(undefined)
    setEditing(fresh)
    setEditorOpen(true)
  }

  const newButton = (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button>
          <PlusIcon />
          New persona
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => openNew(false)}>Blank</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => openNew(true)}>Start from an example</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )

  return (
    <div data-ui className="mx-auto max-w-6xl">
      <PageHeader title="Personas" description="The brand identity agents use when they make content." actions={newButton} />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {loading && (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-32 rounded-xl" />
          ))}
        </div>
      )}
      {!loading && items.length === 0 && !error && (
        <EmptyState icon={PersonIcon} title="No personas yet" description="Create a brand persona so your content always sounds and looks consistent." action={newButton} />
      )}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {items.map((p) => {
          const identity = normalizeIdentity(p.identity)
          const { filled, total } = filledCount({ name: p.name, description: p.description, identity })
          return (
            <Card key={p.id} className="min-w-0 gap-0 p-0">
              <button
                type="button"
                onClick={() => openExisting(p)}
                className="grid min-w-0 gap-3 rounded-xl p-4 text-left hover:bg-accent/40 focus-visible:outline-2 focus-visible:outline-ring"
              >
                <div className="flex min-w-0 items-center gap-3">
                  <Logo p={p} />
                  <div className="grid min-w-0">
                    <span className="truncate font-medium" title={p.name}>
                      {p.name}
                    </span>
                    <span className="truncate text-sm text-muted-foreground" title={identity.slogan}>
                      {identity.slogan}
                    </span>
                  </div>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <div className="flex gap-1" aria-hidden>
                    {identity.colors.slice(0, 6).map((c, i) => (
                      <span key={i} className="size-5 rounded-full border" style={{ backgroundColor: c.hex }} title={c.name} />
                    ))}
                  </div>
                  <span className="text-xs text-muted-foreground">
                    {filled} of {total} filled
                  </span>
                </div>
              </button>
            </Card>
          )
        })}
      </div>
      <PersonaEditor persona={editing} initial={initial} open={editorOpen} onOpenChange={setEditorOpen} onSaved={load} />
    </div>
  )
}
