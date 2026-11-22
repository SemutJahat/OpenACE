import { Cross2Icon, PlusIcon, TrashIcon } from "@radix-ui/react-icons"
import { toggleAfter, unknownAfter, validateFlow } from "../flow"
import type { RoleInfo, TeamStage } from "../api"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { LibraryField, LibrarySelect } from "./libraryFields"

/** Editor daftar tahap: id, peran, dan tahap yang ditunggu. */
export default function FlowEditor({
  stages,
  roles,
  onChange,
}: {
  stages: TeamStage[]
  roles: RoleInfo[]
  onChange: (s: TeamStage[]) => void
}) {
  const problem = validateFlow(stages)
  const update = (i: number, patch: Partial<TeamStage>) =>
    onChange(stages.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const rename = (i: number, id: string) =>
    onChange(
      stages.map((s, j) => {
        if (j === i) return { ...s, id }
        const old = stages[i].id
        return old && (s.after ?? []).includes(old) ? { ...s, after: (s.after ?? []).map((a) => (a === old ? id : a)) } : s
      }),
    )
  const remove = (i: number) => {
    const gone = stages[i].id
    onChange(stages.filter((_, j) => j !== i).map((s) => ({ ...s, after: (s.after ?? []).filter((a) => a !== gone) })))
  }
  const add = () => {
    let n = stages.length + 1
    while (stages.some((s) => s.id === `tahap-${n}`)) n++
    onChange([...stages, { id: `tahap-${n}`, role: roles[0]?.id ?? "", after: [] }])
  }

  return (
    <div data-ui className="flex flex-col gap-3">
      {stages.map((s, i) => {
        const others = stages.filter((o, j) => j !== i && o.id)
        const after = s.after ?? []
        const knownIds = others.map((o) => o.id)
        const unknown = unknownAfter(after, knownIds)
        return (
          <div key={i} className="rounded-lg border bg-card/50 p-3">
            <div className="flex items-start gap-3">
              <span className="mt-1 flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium text-muted-foreground">{i + 1}</span>
              <div className="grid flex-1 gap-3 sm:grid-cols-2">
                <LibraryField label="Id tahap">
                  <Input value={s.id} onChange={(e) => rename(i, e.target.value)} aria-label="Id tahap" />
                </LibraryField>
                <LibraryField label="Peran">
                  <LibrarySelect
                    value={s.role}
                    onChange={(v) => update(i, { role: v })}
                    options={roles.map((r) => ({ value: r.id, label: r.name }))}
                    emptyLabel="(pilih peran)"
                    ariaLabel="Peran tahap"
                  />
                </LibraryField>
                <div className="sm:col-span-2">
                  <LibraryField label="Setelah" hint={after.length === 0 ? "Tanpa tunggu: tahap ini bisa langsung jalan." : undefined}>
                    <div role="group" aria-label="Menunggu tahap" className="flex flex-wrap gap-1.5">
                      {others.map((o) => {
                        const on = after.includes(o.id)
                        return (
                          <Button
                            key={o.id}
                            type="button"
                            size="xs"
                            variant={on ? "secondary" : "outline"}
                            aria-pressed={on}
                            className={cn(on && "border-primary/40")}
                            onClick={() => update(i, { after: toggleAfter(after, o.id, knownIds) })}
                          >
                            {o.id}
                          </Button>
                        )
                      })}
                      {unknown.map((a) => (
                        <Button
                          key={`unknown:${a}`}
                          type="button"
                          size="xs"
                          variant="destructive"
                          aria-label={`Hapus tunggu tahap tidak dikenal: ${a || "(kosong)"}`}
                          title="Tahap tidak dikenal; klik untuk menghapus"
                          onClick={() => update(i, { after: after.filter((x) => x !== a) })}
                        >
                          {a || "(kosong)"}
                          <Cross2Icon />
                        </Button>
                      ))}
                      {others.length === 0 && unknown.length === 0 && <span className="text-xs text-muted-foreground">Belum ada tahap lain.</span>}
                    </div>
                  </LibraryField>
                </div>
              </div>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button type="button" variant="ghost" size="icon-sm" aria-label="Hapus tahap" onClick={() => remove(i)}>
                    <TrashIcon />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>Hapus tahap</TooltipContent>
              </Tooltip>
            </div>
          </div>
        )
      })}
      <div>
        <Button type="button" variant="outline" size="sm" onClick={add}>
          <PlusIcon /> Tambah tahap
        </Button>
      </div>
      {problem && (
        <Alert variant="destructive">
          <AlertDescription>{problem}</AlertDescription>
        </Alert>
      )}
    </div>
  )
}
