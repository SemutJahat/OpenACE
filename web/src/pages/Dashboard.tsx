import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import {
  listAgents,
  listAssets,
  listBridgeAccounts,
  listPlanItems,
  listProductions,
  listRecentUploads,
  listSocialAccounts,
  listTeams,
  type AgentInfo,
  type AssetInfo,
  type BridgeAccount,
  type PlanItem,
  type ProductionInfo,
  type RecentUpload,
  type SocialAccount,
  type Team,
} from "../api"
import { CheckIcon, Cross2Icon, ExternalLinkIcon, PlusIcon, VideoIcon } from "@radix-ui/react-icons"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { EmptyState } from "@/components/app/EmptyState"
import { PageHeader } from "@/components/app/PageHeader"
import { NewProductionDialog } from "@/components/NewProductionDialog"
import { ProductionCard } from "@/components/dashboard/ProductionCard"
import { addDays, formatDateLong, todayISO } from "../calendar"
import { bridgeLine, bridgeSummary, dashboardCounts, quotaLeftText, lowestQuota, mergeSettled, pickProductions, upcomingItems } from "../dashboard"
import { OPEN_NEW_PRODUCTION_EVENT, takePendingNewProduction } from "../nav"
import { uploadStatusLabel } from "../exportView"
import { relativeTime } from "../productionsHelpers"
import { navigate, routeHash, type Page } from "../router"
import { useEvents } from "../useEvents"

const RECENT = 8
const EVENTS = new Set(["production", "task", "youtubeUpload", "gdriveArchive", "plan"])

interface Data {
  productions: ProductionInfo[]
  teams: Team[]
  agents: AgentInfo[]
  accounts: BridgeAccount[]
  assets: AssetInfo[]
  items: PlanItem[]
  uploads: RecentUpload[]
  social: SocialAccount[]
}
const EMPTY: Data = { productions: [], teams: [], agents: [], accounts: [], assets: [], items: [], uploads: [], social: [] }

function Stat({ label, value, tone }: { label: string; value: number; tone?: "warn" }) {
  return (
    <Card className="gap-1 py-3">
      <CardContent className="px-4">
        <div className="text-xs text-muted-foreground">{label}</div>
        <div className={tone === "warn" && value > 0 ? "text-2xl font-semibold text-amber-300" : "text-2xl font-semibold"}>{value}</div>
      </CardContent>
    </Card>
  )
}

function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <Card className="min-w-0 gap-3 py-4">
      <CardHeader className="flex items-center justify-between gap-2 px-4">
        <CardTitle className="text-base">{title}</CardTitle>
        {action}
      </CardHeader>
      <CardContent className="grid min-w-0 gap-2 px-4">{children}</CardContent>
    </Card>
  )
}

function PageLink({ page, children }: { page: Page; children: ReactNode }) {
  return (
    <a href={routeHash({ page })} className="text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline">
      {children}
    </a>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 items-start justify-between gap-3 text-sm">
      <span className="shrink-0 text-muted-foreground">{label}</span>
      <span className="min-w-0 text-right">{children}</span>
    </div>
  )
}

function SystemSection({ agents, accounts, assets }: Pick<Data, "agents" | "accounts" | "assets">) {
  const bridge = bridgeSummary(accounts)
  const low = lowestQuota(accounts)
  const active = assets.filter((a) => a.status === "active").length
  const draft = assets.filter((a) => a.status === "draft").length
  return (
    <Section title="System">
      <Row label="Agents">
        {agents.length === 0 ? (
          <span className="text-muted-foreground">None found</span>
        ) : (
          <span className="flex flex-wrap justify-end gap-x-3 gap-y-1">
            {agents.map((a) => (
              <span key={a.id} className="inline-flex items-center gap-1" title={a.installed ? "Installed" : "Not installed"}>
                {a.installed ? <CheckIcon className="text-emerald-400" /> : <Cross2Icon className="text-red-400" />}
                {a.name}
              </span>
            ))}
          </span>
        )}
      </Row>
      <Row label="Bridge">
        {accounts.length === 0 ? (
          <span className="text-muted-foreground">No accounts</span>
        ) : (
          <>
            <span className={bridge.attention > 0 ? "text-amber-300" : undefined}>{bridgeLine(bridge)}</span>
          </>
        )}
      </Row>
      <Row label="Lowest quota">
        {low ? (
          <a href={routeHash({ page: "quota" })} className="underline-offset-4 hover:underline">
            {quotaLeftText(low.percent)} · {low.label} <span className="text-muted-foreground">({low.quota})</span>
          </a>
        ) : (
          <PageLink page="quota">Open Quota</PageLink>
        )}
      </Row>
      <Row label="Assets">
        <a href={routeHash({ page: "assets" })} className="underline-offset-4 hover:underline">
          {active} active · {draft} draft
        </a>
      </Row>
    </Section>
  )
}

function UpcomingSection({ items }: { items: PlanItem[] }) {
  return (
    <Section title="Upcoming schedule" action={<PageLink page="planner">Content Planner</PageLink>}>
      {items.length === 0 ? (
        <p className="text-sm text-muted-foreground">Nothing planned in the next 7 days.</p>
      ) : (
        items.map((i) => (
          <div key={i.id} className="flex min-w-0 items-center justify-between gap-2 text-sm">
            <div className="min-w-0">
              <div className="truncate" title={i.title}>
                {i.title}
              </div>
              <div className="truncate text-xs text-muted-foreground">
                {formatDateLong(i.date)}
                {i.scheduleState === "scheduled" && i.dueDate && ` · production starts ${formatDateLong(i.dueDate)}`}
              </div>
            </div>
            {i.scheduleState === "scheduled" && (
              <Badge variant="outline" className="shrink-0">
                Auto
              </Badge>
            )}
          </div>
        ))
      )}
    </Section>
  )
}

function UploadsSection({ uploads, social }: { uploads: RecentUpload[]; social: SocialAccount[] }) {
  const channel = (u: RecentUpload) => social.find((a) => a.id === u.youtube?.accountId)?.name
  const link = "inline-flex items-center gap-1 text-xs underline-offset-4 hover:underline"
  return (
    <Section title="Recent uploads">
      {uploads.length === 0 ? (
        <p className="text-sm text-muted-foreground">No uploads yet.</p>
      ) : (
        uploads.map((u) => (
          <div key={u.productionId} className="flex min-w-0 items-center justify-between gap-2 text-sm">
            <div className="min-w-0">
              <button
                type="button"
                className="block max-w-full truncate text-left underline-offset-4 hover:underline"
                title={u.title}
                onClick={() => navigate({ page: "board", id: u.productionId })}
              >
                {u.title}
              </button>
              <div className="truncate text-xs text-muted-foreground">
                {relativeTime(u.at)}
                {u.youtube && ` · ${uploadStatusLabel(u.youtube.status)}`}
                {channel(u) && ` · ${channel(u)}`}
              </div>
            </div>
            <div className="flex shrink-0 flex-col items-end gap-0.5">
              {u.youtube?.videoId && (
                <a className={link} href={`https://youtu.be/${u.youtube.videoId}`} target="_blank" rel="noreferrer">
                  YouTube <ExternalLinkIcon />
                </a>
              )}
              {u.drive?.folderUrl && (
                <a className={link} href={u.drive.folderUrl} target="_blank" rel="noreferrer">
                  Drive <ExternalLinkIcon />
                </a>
              )}
            </div>
          </div>
        ))
      )}
    </Section>
  )
}

export default function Dashboard() {
  const [data, setData] = useState<Data>(EMPTY)
  const [error, setError] = useState("")
  const [loaded, setLoaded] = useState(false)
  const [creating, setCreating] = useState(false)
  const [all, setAll] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  const loadSeq = useRef(0)
  const dataRef = useRef<Data>(EMPTY)

  const load = useCallback(async () => {
    const seq = ++loadSeq.current
    const today = todayISO()
    const r = await Promise.allSettled([
      listProductions(),
      listTeams(),
      listAgents(),
      listBridgeAccounts(),
      listAssets(),
      listPlanItems(today, addDays(today, 6)),
      listRecentUploads(5),
      listSocialAccounts(),
    ])
    if (seq !== loadSeq.current) return // a newer load started, or the page unmounted: drop this stale result
    const [productions, teams, agents, accounts, assets, items, uploads, social] = r
    const m = mergeSettled(dataRef.current, { productions, teams, agents, accounts, assets, items, uploads, social })
    dataRef.current = m.data
    setData(m.data)
    setError(m.error)
    setLoaded(true)
  }, [])

  const refresh = useCallback(() => {
    clearTimeout(timer.current)
    timer.current = setTimeout(load, 500)
  }, [load])

  useEffect(() => {
    load()
    return () => {
      clearTimeout(timer.current)
      loadSeq.current++ // ignore loads still in flight after unmount
    }
  }, [load])

  // "Create your first production" from Setup: the dialog loads its own lists when it opens.
  useEffect(() => {
    const take = () => {
      if (takePendingNewProduction()) setCreating(true)
    }
    take()
    window.addEventListener(OPEN_NEW_PRODUCTION_EVENT, take)
    return () => window.removeEventListener(OPEN_NEW_PRODUCTION_EVENT, take)
  }, [])

  useEvents((m) => {
    if (EVENTS.has(m.type)) refresh()
  }, load)

  const counts = useMemo(() => dashboardCounts(data.productions, data.items, new Date()), [data.productions, data.items])
  const shown = useMemo(
    () => pickProductions(data.productions, all ? data.productions.length : RECENT),
    [data.productions, all],
  )
  const upcoming = useMemo(() => upcomingItems(data.items, todayISO()), [data.items])
  const newButton = (
    <Button onClick={() => setCreating(true)}>
      <PlusIcon />
      New production
    </Button>
  )

  return (
    <div data-ui className="mx-auto max-w-6xl">
      <PageHeader title="Dashboard" description="What needs you, what is running, and what is coming up." actions={newButton} />
      {error && (
        <Alert variant="destructive" className="mb-4">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <NewProductionDialog open={creating} onOpenChange={setCreating} onCreated={(id) => navigate({ page: "board", id })} />
      <div className="mb-4 grid grid-cols-2 gap-3 xl:grid-cols-4">
        <Stat label="Needs you" value={counts.needsYou} tone="warn" />
        <Stat label="Running" value={counts.running} />
        <Stat label="Done this week" value={counts.doneWeek} />
        <Stat label="Scheduled next 7 days" value={counts.scheduled} />
      </div>
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <div className="min-w-0 md:col-span-2 xl:col-span-1">
          <Section
            title="Running & recent productions"
            action={
              data.productions.length > RECENT && (
                <Button variant="ghost" size="sm" onClick={() => setAll((a) => !a)}>
                  {all ? "Show fewer" : `View all (${data.productions.length})`}
                </Button>
              )
            }
          >
            {!loaded ? (
              <div className="grid gap-3 sm:grid-cols-2">
                {[0, 1].map((i) => (
                  <Skeleton key={i} className="h-32 rounded-xl" />
                ))}
              </div>
            ) : data.productions.length === 0 && !error ? (
              <EmptyState icon={VideoIcon} title="No productions yet" description="Create your first production to get started." action={newButton} />
            ) : (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                {shown.map((p) => (
                  <ProductionCard key={p.id} p={p} teamName={data.teams.find((t) => t.id === p.templateId)?.name ?? p.templateId} />
                ))}
              </div>
            )}
          </Section>
        </div>
        <div className="min-w-0 md:col-span-2 xl:col-span-1 xl:row-span-2">
          <SystemSection agents={data.agents} accounts={data.accounts} assets={data.assets} />
        </div>
        <div className="grid min-w-0 gap-4 md:col-span-2 md:grid-cols-2 xl:col-span-1">
          <UpcomingSection items={upcoming} />
          <UploadsSection uploads={data.uploads} social={data.social} />
        </div>
      </div>
    </div>
  )
}
