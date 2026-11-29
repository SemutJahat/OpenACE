import { useCallback, useEffect, useState } from "react"
import { ArchiveIcon, MagnifyingGlassIcon, UploadIcon } from "@radix-ui/react-icons"
import { toast } from "sonner"
import {
  activateAsset,
  archiveAsset,
  ASSET_KINDS,
  ASSET_STATUSES,
  assetFileURL,
  buildAssetForm,
  createAsset,
  deleteAsset,
  getAsset,
  listAssets,
  safeHref,
  updateAsset,
  type AssetDetail,
  type AssetInfo,
} from "../api"
import { originLabel } from "../board"
import { isAudioFile, isImageFile } from "../assets"
import { kindLabel, statusLabel } from "../labels"
import { thumbKey, useAssetThumbs } from "../useAssetThumbs"
import { ConfirmDialog } from "@/components/app/ConfirmDialog"
import { PageHeader } from "@/components/app/PageHeader"
import { EmptyState } from "@/components/app/EmptyState"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Separator } from "@/components/ui/separator"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { LibraryField, LibrarySelect } from "@/components/libraryFields"
import { cn } from "@/lib/utils"
import { assetStatusBadge } from "../statusMeta"

function AssetStatusBadge({ status }: { status: string }) {
  return (
    <Badge variant="outline" data-status={status} className={assetStatusBadge(status)}>
      {statusLabel(status)}
    </Badge>
  )
}

/** Asset thumbnail: tried as an image from the first file; hidden if there is none. `className="small"` sets a 36px size. */
export function AssetThumb({ asset, file, className }: { asset: AssetInfo; file?: string; className?: string }) {
  const small = (className ?? "").split(/\s+/).includes("small")
  const size = small ? "size-9 shrink-0" : "h-28 w-full"
  const rest = (className ?? "").split(/\s+/).filter((c) => c && c !== "small").join(" ")
  if (!file || !isImageFile(file))
    return <div className={cn("flex items-center justify-center rounded bg-muted text-xs text-muted-foreground", small && "overflow-hidden text-[9px]", size, rest)}>{kindLabel(asset.kind)}</div>
  return <img className={cn("rounded bg-muted object-cover", size, rest)} src={assetFileURL(asset.id, asset.version, file)} alt={asset.name} loading="lazy" />
}

function AssetForm({
  asset,
  onDone,
  onCancel,
}: {
  asset?: AssetInfo
  onDone: () => void
  onCancel: () => void
}) {
  const [kind, setKind] = useState(asset?.kind ?? "character")
  const [name, setName] = useState(asset?.name ?? "")
  const [description, setDescription] = useState(asset?.description ?? "")
  const [tags, setTags] = useState((asset?.tags ?? []).join(", "))
  const [files, setFiles] = useState<File[]>([])
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      const fd = buildAssetForm({ kind, name, description, tags, files })
      if (asset) await updateAsset(asset.id, fd)
      else await createAsset(fd)
      toast.success(asset ? "New asset version saved." : "Asset uploaded.")
      onDone()
    } catch (err) {
      setError((err as Error).message)
      toast.error(`Couldn't save the asset: ${(err as Error).message}`)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="grid gap-4" onSubmit={submit}>
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <LibraryField label="Type">
        <LibrarySelect value={kind} onChange={setKind} options={ASSET_KINDS.map((k) => ({ value: k, label: kindLabel(k) }))} ariaLabel="Type" />
      </LibraryField>
      <LibraryField label="Name" htmlFor="asset-name">
        <Input id="asset-name" value={name} onChange={(e) => setName(e.target.value)} required />
      </LibraryField>
      <LibraryField label="Description" htmlFor="asset-desc">
        <Textarea id="asset-desc" value={description} onChange={(e) => setDescription(e.target.value)} rows={3} />
      </LibraryField>
      <LibraryField label="Tags (separate with commas)" htmlFor="asset-tags">
        <Input id="asset-tags" value={tags} onChange={(e) => setTags(e.target.value)} />
      </LibraryField>
      <LibraryField label={asset ? "New file (optional, creates a new version)" : "File (image or audio, max 25 MiB)"} htmlFor="asset-files">
        <Input id="asset-files" type="file" multiple accept="image/*,audio/*" onChange={(e) => setFiles(Array.from(e.target.files ?? []))} required={!asset} />
      </LibraryField>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={busy}>
          Save
        </Button>
      </div>
    </form>
  )
}

/** Sheet header; the title is the loaded asset's name, then the list item's, so it stays right after archiving. */
function AssetSheetHeader({ name }: { name?: string }) {
  return (
    <SheetHeader>
      <SheetTitle>{name || "Asset"}</SheetTitle>
      <SheetDescription>Details, versions, and the productions that use it.</SheetDescription>
    </SheetHeader>
  )
}

/** The "used by" line for the delete dialog; empty when no production uses the asset. */
export function usedByText(n: number): string {
  return n > 0 ? `Used by ${n} ${n === 1 ? "production" : "productions"}; their copies stay intact.` : ""
}

function AssetDetailView({
  id,
  fallbackName,
  onChanged,
  onDeleted,
}: {
  id: string
  fallbackName?: string
  onChanged: () => void
  onDeleted: () => void
}) {
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [d, setD] = useState<AssetDetail | null>(null)
  const [error, setError] = useState("")
  const [editing, setEditing] = useState(false)

  const load = useCallback(async () => {
    try {
      setD(await getAsset(id))
      setError("")
    } catch (e) {
      setError((e as Error).message)
    }
  }, [id])
  useEffect(() => {
    load()
  }, [load])

  async function act(fn: () => Promise<void>, ok: string) {
    try {
      await fn()
      toast.success(ok)
      await load()
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  if (!d)
    return (
      <>
        <AssetSheetHeader name={fallbackName} />
        <div className="px-4">
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : (
            <div className="space-y-3">
              <Skeleton className="h-6 w-2/3" />
              <Skeleton className="h-28 w-full" />
              <Skeleton className="h-16 w-full" />
            </div>
          )}
        </div>
      </>
    )
  const a = d.asset
  const usedBy = usedByText((d.productions ?? []).length)
  const versions = [...(d.versions ?? [])].sort((x, y) => y.version - x.version)
  return (
    <>
      <AssetSheetHeader name={a.name || fallbackName} />
      <div className="flex flex-col gap-4 overflow-y-auto px-4 pb-6">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge variant="secondary">{kindLabel(a.kind)}</Badge>
          <AssetStatusBadge status={a.status} />
          {a.origin && <Badge variant="outline">{originLabel(a.origin)}</Badge>}
        </div>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {a.origin === "external" && a.sourceUrl && (
          <p className="text-sm text-muted-foreground">
            Source:{" "}
            {safeHref(a.sourceUrl) ? (
              <a href={safeHref(a.sourceUrl)!} target="_blank" rel="noopener noreferrer" className="underline">
                {a.sourceUrl}
              </a>
            ) : (
              a.sourceUrl
            )}
          </p>
        )}
        {a.description && <p className="text-sm">{a.description}</p>}
        {(a.tags ?? []).length > 0 && <div className="text-sm text-muted-foreground">{(a.tags ?? []).map((t) => `#${t}`).join(" ")}</div>}
        <div className="flex flex-wrap gap-2">
          {a.status !== "active" && (
            <Button size="sm" onClick={() => act(() => activateAsset(a.id), "Asset activated.")}>
              Activate
            </Button>
          )}
          {a.status !== "archived" && (
            <Button size="sm" variant="outline" onClick={() => act(() => archiveAsset(a.id), "Asset archived.")}>
              Archive
            </Button>
          )}
          <Button size="sm" variant="destructive" onClick={() => setConfirmDelete(true)}>
            Delete
          </Button>
          <Button size="sm" variant="outline" onClick={() => setEditing((v) => !v)}>
            Edit
          </Button>
        </div>
        <ConfirmDialog
          open={confirmDelete}
          onOpenChange={setConfirmDelete}
          title={`Delete "${a.name}"?`}
          description={`This removes the asset and all its versions from the library. It can't be undone.${
            usedBy ? ` ${usedBy}` : ""
          }`}
          confirmLabel="Delete"
          destructive
          onConfirm={async () => {
            try {
              await deleteAsset(a.id)
            } catch (e) {
              toast.error((e as Error).message)
              throw e
            }
            toast.success("Asset deleted.")
            onDeleted()
          }}
        />
        {editing && (
          <div className="space-y-3 rounded-lg border p-3">
            <h3 className="text-sm font-medium">Edit asset (new version): {a.name}</h3>
            <AssetForm
              asset={a}
              onCancel={() => setEditing(false)}
              onDone={() => {
                setEditing(false)
                load()
                onChanged()
              }}
            />
          </div>
        )}
        <Separator />
        <h3 className="text-sm font-medium">Versions</h3>
        {versions.map((v) => (
          <div key={v.version} className="space-y-2 rounded-lg border p-3">
            <div className="text-sm">
              <b>v{v.version}</b> <span className="text-muted-foreground">{v.createdAt && new Date(v.createdAt).toLocaleString("en-US")}</span>
            </div>
            <ul className="space-y-2">
              {(v.files ?? []).map((f) => {
                const url = assetFileURL(a.id, v.version, f)
                return (
                  <li key={f} className="space-y-1 text-sm">
                    <a href={url} target="_blank" rel="noreferrer" className="underline">
                      {f}
                    </a>
                    {isImageFile(f) && <img className="max-h-48 rounded border" src={url} alt={f} />}
                    {isAudioFile(f) && <audio className="w-full" src={url} controls />}
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
        <Separator />
        <h3 className="text-sm font-medium">Used by productions</h3>
        <ul className="space-y-1 text-sm">
          {(d.productions ?? []).map((p) => (
            <li key={p.id}>
              {p.title} <span className="text-muted-foreground">· v{p.version}</span>
            </li>
          ))}
          {(d.productions ?? []).length === 0 && <li className="text-muted-foreground">Not used yet.</li>}
        </ul>
      </div>
    </>
  )
}

export default function Assets() {
  const [assets, setAssets] = useState<AssetInfo[]>([])
  const [kind, setKind] = useState("")
  const [status, setStatus] = useState("")
  const [q, setQ] = useState("")
  const [error, setError] = useState("")
  const [loaded, setLoaded] = useState(false)
  const [uploading, setUploading] = useState(false)
  // The Sheet's id stays set while it slides out, so its content doesn't go blank.
  const [openId, setOpenId] = useState("")
  const [sheetOpen, setSheetOpen] = useState(false)
  const thumbs = useAssetThumbs(assets)

  const load = useCallback(async () => {
    try {
      const list = (await listAssets({ kind, status, q })) ?? []
      setAssets(list)
      setError("")
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoaded(true)
    }
  }, [kind, status, q])

  useEffect(() => {
    const t = setTimeout(load, 200)
    return () => clearTimeout(t)
  }, [load])

  const openAsset = assets.find((a) => a.id === openId)
  const filtered = kind !== "" || status !== "" || q !== ""

  return (
    <div data-ui>
      <PageHeader
        title="Assets"
        description="Characters, locations, voices, and other material productions use."
        actions={
          <Button onClick={() => setUploading(true)}>
            <UploadIcon /> Upload asset
          </Button>
        }
      />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Tabs value={kind === "" ? "all" : kind} onValueChange={(v) => setKind(v === "all" ? "" : v)} className="min-w-0 max-w-full">
          <TabsList aria-label="Filter by type">
            <TabsTrigger value="all">All types</TabsTrigger>
            {ASSET_KINDS.map((k) => (
              <TabsTrigger key={k} value={k}>
                {kindLabel(k)}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <LibrarySelect
          value={status}
          onChange={setStatus}
          emptyLabel="Status (excluding archived)"
          options={ASSET_STATUSES.map((s) => ({ value: s, label: statusLabel(s) }))}
          ariaLabel="Filter by status"
          className="w-52"
        />
        <div className="relative w-full sm:ml-auto sm:w-64">
          <MagnifyingGlassIcon aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search name, description, tags" aria-label="Search" className="pl-8" />
        </div>
      </div>
      {!loaded ? (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-44 rounded-xl" />
          ))}
        </div>
      ) : assets.length === 0 ? (
        <EmptyState
          icon={ArchiveIcon}
          title={filtered ? "No matching assets" : "No assets yet"}
          description={filtered ? "Change the filters or search words." : "Upload images or audio for productions to use."}
          action={
            !filtered && (
              <Button onClick={() => setUploading(true)}>
                <UploadIcon /> Upload asset
              </Button>
            )
          }
        />
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          {assets.map((a) => (
            <button
              type="button"
              key={a.id}
              aria-label={`Open asset ${a.name}`}
              className={cn(
                "flex flex-col gap-2 rounded-xl border bg-card p-3 text-left transition-colors hover:bg-accent/40 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
                sheetOpen && openId === a.id && "border-primary/60",
              )}
              onClick={() => {
                setOpenId(a.id)
                setSheetOpen(true)
              }}
            >
              <AssetThumb asset={a} file={thumbs[thumbKey(a)]} />
              <span className="truncate text-sm font-medium" title={a.name}>
                {a.name}
              </span>
              <span className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                <span>{kindLabel(a.kind)}</span>
                <AssetStatusBadge status={a.status} />
                {a.origin && a.origin !== "owner" && <span>{originLabel(a.origin)}</span>}
              </span>
            </button>
          ))}
        </div>
      )}

      <Dialog open={uploading} onOpenChange={setUploading}>
        <DialogContent data-ui>
          <DialogHeader>
            <DialogTitle>Upload asset</DialogTitle>
            <DialogDescription>Choose a type, give it a name, then upload an image or audio.</DialogDescription>
          </DialogHeader>
          <AssetForm
            onCancel={() => setUploading(false)}
            onDone={() => {
              setUploading(false)
              load()
            }}
          />
        </DialogContent>
      </Dialog>

      <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
        <SheetContent data-ui className="w-[560px] gap-0 sm:max-w-[560px]">
          {openId ? (
            <AssetDetailView
              key={openId}
              id={openId}
              fallbackName={openAsset?.name}
              onChanged={load}
              onDeleted={() => {
                setSheetOpen(false)
                load()
              }}
            />
          ) : (
            <AssetSheetHeader />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}
