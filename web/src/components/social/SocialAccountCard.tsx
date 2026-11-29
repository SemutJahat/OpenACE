import { ExternalLinkIcon, ReloadIcon, TrashIcon } from "@radix-ui/react-icons"
import type { Persona, SocialAccount } from "../../api"
import { PLATFORMS } from "../../social"
import { TONE_BADGE } from "../../statusMeta"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

/** The Select cannot hold an empty value, so "No brand" has its own. */
const NO_BRAND = "__none__"

/** Radix has no brand icons: a lettered tile stands in. */
export function PlatformTile({ platform }: { platform: SocialAccount["platform"] }) {
  const label = PLATFORMS.find((p) => p.id === platform)?.label ?? platform
  return (
    <span
      aria-hidden
      className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted text-sm font-semibold text-muted-foreground"
    >
      {label.charAt(0)}
    </span>
  )
}

/** Only an http(s) address becomes a link. */
function safeLink(url: string): string {
  return /^https?:\/\//i.test(url) ? url : ""
}

export function SocialAccountCard({
  account: a,
  brands,
  busy,
  onBrand,
  onReconnect,
  onDelete,
}: {
  account: SocialAccount
  brands: Persona[]
  busy: boolean
  onBrand: (personaId: string) => void
  onReconnect: () => void
  onDelete: () => void
}) {
  const link = safeLink(a.url)
  const selectId = `brand-${a.id}`
  // A brand that no longer shows in the list still has to render its own name.
  const known = brands.some((b) => b.id === a.personaId)
  return (
    <Card data-account={a.id} className="min-w-0 gap-0 py-4">
      <CardContent className="flex flex-col gap-3 px-4">
        <div className="flex items-start gap-3">
          <PlatformTile platform={a.platform} />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="truncate font-medium">{a.name}</span>
              {a.platform === "youtube" && (
                <Badge variant="outline" className={a.connected ? TONE_BADGE.success : TONE_BADGE.warning}>
                  {a.connected ? "Connected" : "Needs reconnect"}
                </Badge>
              )}
            </div>
            {a.handle && <div className="truncate text-sm text-muted-foreground">{a.handle}</div>}
            {link && (
              <a
                className="inline-flex max-w-full items-center gap-1 text-sm text-blue-400 hover:underline"
                href={link}
                target="_blank"
                rel="noopener noreferrer"
              >
                <ExternalLinkIcon className="size-3.5 shrink-0" aria-hidden />
                <span className="truncate">{link.replace(/^https?:\/\//i, "")}</span>
              </a>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {a.platform === "youtube" && (
              <Button variant="outline" size="xs" disabled={busy} onClick={onReconnect}>
                <ReloadIcon />
                Reconnect
              </Button>
            )}
            <Button variant="ghost" size="icon-sm" aria-label={`Delete ${a.name}`} disabled={busy} onClick={onDelete}>
              <TrashIcon />
            </Button>
          </div>
        </div>
        <div className="flex items-center gap-3">
          <Label htmlFor={selectId} className="w-12 shrink-0">
            Brand
          </Label>
          <Select value={a.personaId || NO_BRAND} disabled={busy} onValueChange={(v) => onBrand(v === NO_BRAND ? "" : v)}>
            <SelectTrigger id={selectId} size="sm" className="w-full max-w-60">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NO_BRAND}>No brand</SelectItem>
              {!known && a.personaId && <SelectItem value={a.personaId}>{a.personaName || a.personaId}</SelectItem>}
              {brands.map((b) => (
                <SelectItem key={b.id} value={b.id}>
                  {b.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </CardContent>
    </Card>
  )
}
