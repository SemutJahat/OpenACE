import { useEffect, useState } from "react"
import { toast } from "sonner"
import {
  createProfile,
  listAgentModels,
  updateProfile,
  type AgentInfo,
  type AgentModel,
  type Profile,
} from "../api"
import { DEFAULT_MODEL, OTHER_MODEL, modelChoices } from "../modelChoices"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

interface Props {
  agents: AgentInfo[]
  initial?: Profile
  /** Gets the saved profile. */
  onSaved: (p: Profile) => void
}

export default function ProfileForm({ agents, initial, onSaved }: Props) {
  const [name, setName] = useState(initial?.name ?? "")
  const [agentId, setAgentId] = useState(initial?.agentId ?? agents[0]?.id ?? "")
  const [model, setModel] = useState(initial?.model ?? "")
  const [other, setOther] = useState(false)
  const [effort, setEffort] = useState(initial?.effort ?? "")
  const [extra, setExtra] = useState((initial?.extraArgs ?? []).join(" "))
  const [models, setModels] = useState<AgentModel[]>([])
  const [loadingModels, setLoadingModels] = useState(false)
  const [modelsError, setModelsError] = useState("")
  const [saving, setSaving] = useState(false)

  // Agents may arrive after mount (create mode): pick the first one once they do.
  useEffect(() => {
    setAgentId((cur) => cur || (agents[0]?.id ?? ""))
  }, [agents])

  useEffect(() => {
    if (!agentId) return
    let stale = false
    setLoadingModels(true)
    setModelsError("")
    listAgentModels(agentId)
      .then((r) => {
        if (stale) return
        setModels(r.models ?? [])
        setModelsError(r.error ?? "")
      })
      .catch((e: Error) => {
        if (stale) return
        setModels([])
        setModelsError(e.message)
      })
      .finally(() => {
        if (!stale) setLoadingModels(false)
      })
    return () => {
      stale = true
    }
  }, [agentId])

  const choices = modelChoices(models, model)
  const selectValue = other ? OTHER_MODEL : model === "" ? DEFAULT_MODEL : model

  function pickModel(v: string) {
    if (v === DEFAULT_MODEL) {
      setOther(false)
      setModel("")
    } else if (v === OTHER_MODEL) {
      setOther(true)
      setModel("")
    } else {
      setOther(false)
      setModel(v)
    }
  }

  function pickAgent(v: string) {
    setAgentId(v)
    setModel("")
    setOther(false)
    setModels([])
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (needsModel && !model.trim()) {
      toast.error("Choose a model for this agent.")
      return
    }
    setSaving(true)
    const body = { name, model, effort: needsModel ? "" : effort, extraArgs: extra.split(/\s+/).filter(Boolean) }
    try {
      if (initial) {
        const saved = await updateProfile(initial.id, body)
        toast.success(`Profile ${saved.name} updated.`)
        onSaved(saved)
      } else {
        const saved = await createProfile({ ...body, agentId })
        toast.success(`Profile ${saved.name} saved.`)
        setName("")
        setModel("")
        setOther(false)
        setEffort("")
        setExtra("")
        onSaved(saved)
      }
    } catch (err) {
      toast.error((err as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const needsModel = agentId === "gemini-bridge"
  const idp = initial ? `prof-${initial.id}` : "prof"

  return (
    <form className="grid max-w-md gap-4" onSubmit={submit}>
      <div className="grid gap-2">
        <Label htmlFor={`${idp}-name`}>Name</Label>
        <Input id={`${idp}-name`} value={name} onChange={(e) => setName(e.target.value)} required />
      </div>
      <div className="grid gap-2">
        <Label htmlFor={`${idp}-agent`}>Agent</Label>
        <Select value={agentId} onValueChange={pickAgent} disabled={!!initial}>
          <SelectTrigger id={`${idp}-agent`} className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {agents.map((a) => (
              <SelectItem key={a.id} value={a.id}>
                {a.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="grid gap-2">
        <Label htmlFor={`${idp}-model`}>Model</Label>
        <Select value={selectValue} onValueChange={pickModel}>
          <SelectTrigger id={`${idp}-model`} className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {!needsModel && <SelectItem value={DEFAULT_MODEL}>Default (CLI built-in)</SelectItem>}
            {choices.map((m) => (
              <SelectItem
                key={m.id}
                value={m.id}
                suffix={m.label !== m.id ? <span className="text-xs text-muted-foreground">{m.id}</span> : undefined}
              >
                {m.label}
              </SelectItem>
            ))}
            <SelectItem value={OTHER_MODEL}>Other…</SelectItem>
          </SelectContent>
        </Select>
        {loadingModels && <p className="text-xs text-muted-foreground">Loading models…</p>}
        {modelsError && <p className="text-xs text-muted-foreground">{modelsError}</p>}
        {other && (
          <Input
            aria-label="Model name"
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder="model id"
          />
        )}
      </div>
      {!needsModel && (
        <div className="grid gap-2">
          <Label htmlFor={`${idp}-effort`}>Effort</Label>
          <Input id={`${idp}-effort`} value={effort} onChange={(e) => setEffort(e.target.value)} />
        </div>
      )}
      <div className="grid gap-2">
        <Label htmlFor={`${idp}-extra`}>Extra arguments</Label>
        <Input id={`${idp}-extra`} value={extra} onChange={(e) => setExtra(e.target.value)} placeholder="--debug --foo" />
      </div>
      <div>
        <Button type="submit" disabled={!agentId || saving || (needsModel && !model.trim())}>
          {initial ? "Save changes" : "Save profile"}
        </Button>
      </div>
    </form>
  )
}
