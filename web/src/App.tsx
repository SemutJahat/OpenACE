import type React from "react"
import { useCallback, useEffect, useRef, useState } from "react"
import {
  ArchiveIcon,
  BlendingModeIcon,
  CalendarIcon,
  DesktopIcon,
  FileTextIcon,
  IdCardIcon,
  ImageIcon,
  LayersIcon,
  LightningBoltIcon,
  MixerHorizontalIcon,
  PersonIcon,
  VideoIcon,
} from "@radix-ui/react-icons"
import { Logo } from "./components/app/Logo"
import Productions from "./pages/Productions"
import Agents from "./pages/Agents"
import Sessions from "./pages/Sessions"
import Assets from "./pages/Assets"
import Teams from "./pages/Teams"
import Roles from "./pages/Roles"
import Skills from "./pages/Skills"
import Gallery from "./pages/Gallery"
import Copywriting from "./pages/Copywriting"
import Personas from "./pages/Personas"
import Visual from "./pages/Visual"
import ContentPlanner from "./pages/ContentPlanner"
import Setup from "./pages/Setup"
import SetupReminder from "./components/SetupReminder"
import { getSetup, listProductions } from "./api"
import { needsYouCount } from "./masterdata"
import { useEvents } from "./useEvents"
import { OPEN_AGENTS_EVENT, OPEN_NEW_PRODUCTION_EVENT, OPEN_PRODUCTION_EVENT, OPEN_SETUP_EVENT, SETUP_CLOSED_EVENT, takePendingSetupStep } from "./nav"
import type { SetupStatus, SetupStep } from "./setup"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import type { StatusIcon } from "@/statusMeta"

type Page = "productions" | "gallery" | "planner" | "personas" | "copywriting" | "visual" | "roles" | "teams" | "skills" | "assets" | "agents" | "sessions"

const NAV: { group: string; items: { id: Page; label: string; icon: StatusIcon }[] }[] = [
  {
    group: "Work",
    items: [
      { id: "productions", label: "Productions", icon: VideoIcon },
      { id: "gallery", label: "Gallery", icon: ImageIcon },
      { id: "planner", label: "Content Planner", icon: CalendarIcon },
    ],
  },
  {
    group: "Brand",
    items: [{ id: "personas", label: "Personas", icon: PersonIcon }],
  },
  {
    group: "Master Data",
    items: [
      { id: "copywriting", label: "Copywriting", icon: FileTextIcon },
      { id: "visual", label: "Visual", icon: BlendingModeIcon },
    ],
  },
  {
    group: "Crew",
    items: [
      { id: "roles", label: "Roles", icon: IdCardIcon },
      { id: "teams", label: "Teams", icon: LayersIcon },
      { id: "skills", label: "Skills", icon: LightningBoltIcon },
      { id: "assets", label: "Assets", icon: ArchiveIcon },
    ],
  },
  {
    group: "System",
    items: [
      { id: "agents", label: "Agents", icon: MixerHorizontalIcon },
      { id: "sessions", label: "Sessions", icon: DesktopIcon },
    ],
  },
]

const VIEWS: Record<Page, () => React.ReactElement> = {
  productions: Productions,
  gallery: Gallery,
  planner: ContentPlanner,
  personas: Personas,
  copywriting: Copywriting,
  visual: Visual,
  assets: Assets,
  teams: Teams,
  roles: Roles,
  skills: Skills,
  agents: Agents,
  sessions: Sessions,
}

/** The needs-you count for the sidebar, refreshed (debounced) on production and task events. */
function useNeedsYou(kind: string): number {
  const [count, setCount] = useState(0)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const load = useCallback(() => {
    listProductions(kind)
      .then((p) => setCount(needsYouCount(p ?? [])))
      .catch(() => {}) // the badge is a hint; pages show load errors themselves
  }, [kind])
  useEffect(() => () => clearTimeout(timer.current), [])
  useEvents((m) => {
    if (m.type !== "production" && m.type !== "task") return
    clearTimeout(timer.current)
    timer.current = setTimeout(load, 500)
  }, load)
  return count
}

/**
 * Onboarding status for the reminders, reloaded on every page switch, and the
 * setup overlay: opened on load when the server says show, or by openSetup().
 */
function useSetup(page: Page) {
  const [setup, setSetup] = useState<SetupStatus | null>(null)
  const [setupAt, setSetupAt] = useState<{ step?: SetupStep } | null>(null)
  const firstLoad = useRef(true)
  const loadSetup = useCallback(async () => {
    try {
      const s = await getSetup()
      setSetup(s)
      return s
    } catch {
      return null // reminders are a hint; the setup page shows load errors itself
    }
  }, [])
  useEffect(() => {
    loadSetup().then((s) => {
      if (firstLoad.current && s?.show) setSetupAt({})
      firstLoad.current = false
    })
  }, [page, loadSetup])
  useEffect(() => {
    const go = () => setSetupAt({ step: takePendingSetupStep() })
    window.addEventListener(OPEN_SETUP_EVENT, go)
    return () => window.removeEventListener(OPEN_SETUP_EVENT, go)
  }, [])
  const closeSetup = useCallback(() => {
    setSetupAt(null)
    window.dispatchEvent(new Event(SETUP_CLOSED_EVENT))
    loadSetup()
  }, [loadSetup])
  return { setup, setupAt, closeSetup, loadSetup }
}

export default function App() {
  const [page, setPage] = useState<Page>("productions")
  const needsYou: Partial<Record<Page, number>> = {
    productions: useNeedsYou("content"),
    copywriting: useNeedsYou("copywriting"),
    visual: useNeedsYou("visual"),
    planner: useNeedsYou("plan"),
  }
  useEffect(() => {
    const go = () => setPage("productions")
    window.addEventListener(OPEN_PRODUCTION_EVENT, go)
    window.addEventListener(OPEN_NEW_PRODUCTION_EVENT, go)
    return () => {
      window.removeEventListener(OPEN_PRODUCTION_EVENT, go)
      window.removeEventListener(OPEN_NEW_PRODUCTION_EVENT, go)
    }
  }, [])
  const { setup, setupAt, closeSetup, loadSetup } = useSetup(page)
  useEffect(() => {
    const go = () => setPage("agents")
    window.addEventListener(OPEN_AGENTS_EVENT, go)
    return () => window.removeEventListener(OPEN_AGENTS_EVENT, go)
  }, [])
  const View = VIEWS[page]
  return (
    <TooltipProvider>
      <div className="flex h-screen overflow-hidden">
        <aside className="flex w-60 shrink-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground">
          <div className="flex h-14 items-center gap-2 px-5">
            <Logo />
            <span className="text-base font-semibold tracking-tight">OpenACE</span>
          </div>
          <nav className="flex flex-1 flex-col gap-5 overflow-y-auto px-3 py-3" aria-label="Main navigation">
            {NAV.map((g) => (
              <div key={g.group} className="flex flex-col gap-0.5">
                <div className="px-2 pb-1 text-xs font-medium text-muted-foreground">{g.group}</div>
                {g.items.map((item) => {
                  const active = page === item.id
                  const Icon = item.icon
                  return (
                    <Button
                      key={item.id}
                      variant="ghost"
                      aria-current={active ? "page" : undefined}
                      onClick={() => setPage(item.id)}
                      className={cn(
                        "h-9 w-full justify-start gap-2.5 px-2 font-normal text-sidebar-foreground/80",
                        active && "bg-sidebar-accent font-medium text-sidebar-accent-foreground hover:bg-sidebar-accent",
                      )}
                    >
                      <Icon className={cn("size-4", active ? "text-sidebar-accent-foreground" : "text-muted-foreground")} />
                      <span className="flex-1 text-left">{item.label}</span>
                      {(needsYou[item.id] ?? 0) > 0 && (
                        <span
                          className="rounded-full bg-amber-500/20 px-1.5 py-0.5 text-xs font-medium tabular-nums text-amber-300"
                          aria-label={`${needsYou[item.id]} ${needsYou[item.id] === 1 ? "needs" : "need"} you`}
                          title={`${needsYou[item.id]} ${needsYou[item.id] === 1 ? "needs" : "need"} you`}
                        >
                          {needsYou[item.id]}
                        </span>
                      )}
                    </Button>
                  )
                })}
              </div>
            ))}
          </nav>
        </aside>
        <main className="min-w-0 flex-1 overflow-auto p-6">
          <SetupReminder
            reminders={setup?.reminders ?? []}
            commandLinkError={setup?.commandLinkError ?? ""}
            onChanged={loadSetup}
          />
          <View />
        </main>
      </div>
      {setupAt && <Setup initialStep={setupAt.step} onClose={closeSetup} />}
      <Toaster position="bottom-right" richColors />
    </TooltipProvider>
  )
}
