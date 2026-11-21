import { validateFlow } from "../flow"
import type { RoleInfo, TeamStage } from "../api"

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
    <div className="flow">
      {stages.map((s, i) => (
        <div className="flow-stage" key={i}>
          <label>
            Id tahap
            <input value={s.id} onChange={(e) => rename(i, e.target.value)} aria-label="Id tahap" />
          </label>
          <label>
            Peran
            <select value={s.role} onChange={(e) => update(i, { role: e.target.value })} aria-label="Peran tahap">
              {!roles.some((r) => r.id === s.role) && <option value={s.role}>{s.role || "(pilih peran)"}</option>}
              {roles.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name}
                </option>
              ))}
            </select>
          </label>
          <label>
            Setelah
            <select
              multiple
              value={s.after ?? []}
              onChange={(e) => update(i, { after: Array.from(e.target.selectedOptions, (o) => o.value) })}
              aria-label="Menunggu tahap"
            >
              {stages.filter((o, j) => j !== i && o.id).map((o) => (
                <option key={o.id} value={o.id}>
                  {o.id}
                </option>
              ))}
            </select>
          </label>
          <button type="button" onClick={() => remove(i)}>
            Hapus tahap
          </button>
        </div>
      ))}
      <button type="button" onClick={add}>
        Tambah tahap
      </button>
      {problem && <div className="error">{problem}</div>}
    </div>
  )
}
