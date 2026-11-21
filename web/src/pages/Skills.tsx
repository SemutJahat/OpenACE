import { useCallback, useEffect, useState } from "react"
import { newId } from "../ids"
import { deleteSkill, getSkill, importSkill, listSkills, resetSkill, saveSkill, type SkillDetail, type SkillSummary } from "../api"

const NEW_TEMPLATE = `---
name: nama-skill
description: Satu kalimat tentang kapan skill ini dipakai.
---

# Judul skill

Tulis langkah-langkah praktisnya di sini.
`

const NAME_RE = /^name:\s*(.+)$/m

export default function Skills() {
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [error, setError] = useState("")
  const [current, setCurrent] = useState<SkillDetail | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [content, setContent] = useState("")
  const [dir, setDir] = useState("")
  const [info, setInfo] = useState("")

  const load = useCallback(async () => {
    try {
      setSkills((await listSkills()) ?? [])
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  async function open(name: string) {
    setError("")
    setInfo("")
    try {
      const d = await getSkill(name)
      setCurrent(d)
      setContent(d.content)
      setIsNew(false)
    } catch (e) {
      setError((e as Error).message)
    }
  }

  async function act(fn: () => Promise<void>, ok: string) {
    setError("")
    setInfo("")
    try {
      await fn()
      setInfo(ok)
      await load()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const save = () =>
    act(async () => {
      const name = isNew ? content.match(NAME_RE)?.[1]?.trim() : current?.name
      if (!name) throw new Error("Frontmatter harus berisi name.")
      if (isNew) {
        const n = newId(name, skills.map((x) => x.name), false)
        if (n.error) throw new Error(n.error)
      }
      await saveSkill(name, content)
      if (isNew) {
        setIsNew(false)
        setCurrent(await getSkill(name))
      } else if (current) {
        setCurrent(await getSkill(current.name))
      }
    }, "Skill disimpan.")

  return (
    <div>
      <h2>Skill</h2>
      {error && <div className="error">{error}</div>}
      {info && <div className="ok">{info}</div>}
      <div className="split">
        <div className="left">
          <div className="row">
            <button
              onClick={() => {
                setCurrent(null)
                setIsNew(true)
                setContent(NEW_TEMPLATE)
              }}
            >
              Skill baru
            </button>
          </div>
          <ul className="list">
            {skills.map((s) => (
              <li key={s.name} className={current?.name === s.name && !isNew ? "selected prod-item" : "prod-item"} onClick={() => open(s.name)}>
                <span>
                  <b>{s.name}</b> <span className={`badge ${s.builtin && !s.edited ? "" : "state-working"}`}>{s.builtin && !s.edited ? "bawaan" : s.builtin ? "diubah" : "buatan sendiri"}</span>
                  <div className="muted">{s.description}</div>
                </span>
              </li>
            ))}
            {skills.length === 0 && <li className="muted">Belum ada skill.</li>}
          </ul>
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault()
              act(async () => {
                await importSkill(dir)
                setDir("")
              }, "Skill diimpor.")
            }}
          >
            <label>
              Impor dari folder (path absolut)
              <input value={dir} onChange={(e) => setDir(e.target.value)} placeholder="/Users/saya/skills/nama-skill" required />
            </label>
            <button type="submit">Impor</button>
          </form>
        </div>
        <div className="right">
          {(current || isNew) && (
            <>
              <h3>{isNew ? "Skill baru" : current?.name}</h3>
              <textarea className="mono" value={content} onChange={(e) => setContent(e.target.value)} rows={24} spellCheck={false} />
              <div className="row">
                <button onClick={save}>Simpan</button>
                {!isNew && current?.builtin && (
                  <button
                    onClick={() =>
                      act(async () => {
                        await resetSkill(current.name)
                        await open(current.name)
                      }, "Dikembalikan ke bawaan.")
                    }
                  >
                    Kembalikan ke bawaan
                  </button>
                )}
                {!isNew && current && !current.builtin && (
                  <button
                    onClick={() =>
                      act(async () => {
                        await deleteSkill(current.name)
                        setCurrent(null)
                      }, "Skill dihapus.")
                    }
                  >
                    Hapus
                  </button>
                )}
              </div>
            </>
          )}
          {!current && !isNew && <p className="muted">Pilih skill untuk mengubah SKILL.md-nya.</p>}
        </div>
      </div>
    </div>
  )
}
