import { useState, type FormEvent } from "react"
import { toast } from "sonner"
import { createSocialAccount, type Persona, type SocialPlatform } from "../../api"
import { PLATFORMS } from "../../social"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

const NO_BRAND = "__none__"

function Form({ platform, brands, onDone }: { platform: Exclude<SocialPlatform, "youtube">; brands: Persona[]; onDone: (saved: boolean) => void }) {
  const [name, setName] = useState("")
  const [handle, setHandle] = useState("")
  const [url, setUrl] = useState("")
  const [personaId, setPersonaId] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError("")
    try {
      await createSocialAccount(platform, { name: name.trim(), handle: handle.trim(), url: url.trim(), personaId })
      toast.success("Account added")
      onDone(true)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const label = PLATFORMS.find((p) => p.id === platform)?.label ?? platform
  return (
    <form onSubmit={submit} className="grid gap-4">
      <DialogHeader>
        <DialogTitle>Add {label} account</DialogTitle>
        <DialogDescription>Productions for the linked brand can then publish to it.</DialogDescription>
      </DialogHeader>
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <div className="grid gap-2">
        <Label htmlFor="sa-name">Name</Label>
        <Input id="sa-name" value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" autoFocus maxLength={120} />
      </div>
      <div className="grid gap-2">
        <Label htmlFor="sa-handle">Handle</Label>
        <Input id="sa-handle" value={handle} onChange={(e) => setHandle(e.target.value)} autoComplete="off" placeholder="@name" />
      </div>
      <div className="grid gap-2">
        <Label htmlFor="sa-url">Link</Label>
        <Input id="sa-url" type="url" value={url} onChange={(e) => setUrl(e.target.value)} autoComplete="off" placeholder="https://" />
      </div>
      <div className="grid gap-2">
        <Label htmlFor="sa-brand">Brand</Label>
        <Select value={personaId || NO_BRAND} onValueChange={(v) => setPersonaId(v === NO_BRAND ? "" : v)}>
          <SelectTrigger id="sa-brand" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={NO_BRAND}>No brand</SelectItem>
            {brands.map((b) => (
              <SelectItem key={b.id} value={b.id}>
                {b.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={() => onDone(false)}>
          Cancel
        </Button>
        <Button type="submit" disabled={busy || !name.trim()}>
          Add account
        </Button>
      </DialogFooter>
    </form>
  )
}

/** The Add account form for one non-YouTube platform; null closes it. */
export function AddAccountDialog({
  platform,
  brands,
  onClose,
}: {
  platform: Exclude<SocialPlatform, "youtube"> | null
  brands: Persona[]
  onClose: () => void
}) {
  return (
    <Dialog open={platform !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        {platform && <Form key={platform} platform={platform} brands={brands} onDone={onClose} />}
      </DialogContent>
    </Dialog>
  )
}
