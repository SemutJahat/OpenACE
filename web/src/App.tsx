import type React from "react"
import { useCallback, useEffect, useRef, useState } from "react"
import {
  ArchiveIcon,
  BlendingModeIcon,
  CalendarIcon,
  DesktopIcon,
  FileTextIcon,
  IdCardIcon,
  HamburgerMenuIcon,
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
import { needsYouLabel, OPEN_AGENTS_EVENT, OPEN_NEW_PRODUCTION_EVENT, OPEN_PRODUCTION_EVENT, OPEN_SETUP_EVENT, SETUP_CLOSED_EVENT, takePendingSetupStep, totalNeedsYou } from "./nav"
import type { SetupStatus, SetupStep } from "./setup"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetTitle, SheetTrigger } from "@/components/ui/sheet"
import { Toaster } from "@/components/ui/sonner"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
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

/**
 * The page list, shared by the full sidebar, the icon rail (compact) and the
 * phone drawer, so items, counts and aria-current stay identical in all three.
 */
function NavList({
  page,
  onPick,
  needsYou,
  compact = false,
}: {
  page: Page
  onPick: (p: Page) => void
  needsYou: Partial<Record<Page, number>>
  compact?: boolean
}) {
  return (
    <nav
      className={cn("flex flex-1 flex-col overflow-y-auto", compact ? "items-center gap-2 px-1.5 py-2" : "gap-4 px-3 py-2")}
      aria-label="Main navigation"
    >
      {NAV.map((g, gi) => (
        <div key={g.group} className={cn("flex flex-col gap-0.5", compact && "items-center gap-1")}>
          {compact ? (
            gi > 0 && <div className="mb-1 h-px w-6 bg-sidebar-border" aria-hidden="true" />
          ) : (
            <div className="px-2 pb-1 text-xs font-medium text-muted-foreground">{g.group}</div>
          )}
          {g.items.map((item) => {
            const active = page === item.id
            const Icon = item.icon
            const count = needsYou[item.id] ?? 0
            if (compact) {
              return (
                <Tooltip key={item.id}>
                  <TooltipTrigger asChild>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={count > 0 ? `${item.label}, ${needsYouLabel(count)}` : item.label}
                      aria-current={active ? "page" : undefined}
                      onClick={() => onPick(item.id)}
                      className={cn(
                        "relative text-sidebar-foreground/80",
                        active && "bg-sidebar-accent text-sidebar-accent-foreground hover:bg-sidebar-accent",
                      )}
                    >
                      <Icon className={cn("size-4", active ? "text-sidebar-accent-foreground" : "text-muted-foreground")} />
                      {count > 0 && (
                        <span
                          className="absolute -top-0.5 -right-0.5 min-w-4 rounded-full bg-amber-500 px-1 text-[10px] leading-4 font-semibold tabular-nums text-black"
                          aria-hidden="true"
                        >
                          {count}
                        </span>
                      )}
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent side="right">{item.label}</TooltipContent>
                </Tooltip>
              )
            }
            return (
              <Button
                key={item.id}
                variant="ghost"
                aria-current={active ? "page" : undefined}
                onClick={() => onPick(item.id)}
                className={cn(
                  "h-8 w-full justify-start gap-2.5 px-2 font-normal text-sidebar-foreground/80",
                  active && "bg-sidebar-accent font-medium text-sidebar-accent-foreground hover:bg-sidebar-accent",
                )}
              >
                <Icon className={cn("size-4", active ? "text-sidebar-accent-foreground" : "text-muted-foreground")} />
                <span className="flex-1 truncate text-left">{item.label}</span>
                {count > 0 && (
                  <span
                    className="rounded-full bg-amber-500/20 px-1.5 py-0.5 text-xs font-medium tabular-nums text-amber-300"
                    aria-label={needsYouLabel(count)}
                    title={needsYouLabel(count)}
                  >
                    {count}
                  </span>
                )}
              </Button>
            )
          })}
        </div>
      ))}
    </nav>
  )
}

/** The phone drawer closes itself once the window is wide enough for the rail or sidebar. */
function useCloseOnWide(open: boolean, close: () => void) {
  useEffect(() => {
    if (!open || typeof window.matchMedia !== "function") return
    const mq = window.matchMedia("(min-width: 768px)")
    const onChange = () => mq.matches && close()
    mq.addEventListener("change", onChange)
    return () => mq.removeEventListener("change", onChange)
  }, [open, close])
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
  const [navOpen, setNavOpen] = useState(false)
  const closeNav = useCallback(() => setNavOpen(false), [])
  useCloseOnWide(navOpen, closeNav)
  const pick = (p: Page) => {
    setPage(p)
    setNavOpen(false)
  }
  const needsYouTotal = totalNeedsYou(needsYou)
  const View = VIEWS[page]
  return (
    <TooltipProvider>
      <div className="flex h-screen flex-col overflow-hidden md:flex-row">
        <Sheet open={navOpen} onOpenChange={setNavOpen}>
          <header className="flex h-12 shrink-0 items-center gap-2 border-b border-sidebar-border bg-sidebar px-2 text-sidebar-foreground md:hidden">
            <SheetTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="relative"
                aria-label={needsYouTotal > 0 ? `Open navigation, ${needsYouLabel(needsYouTotal)}` : "Open navigation"}
              >
                <HamburgerMenuIcon />
                {needsYouTotal > 0 && <span className="absolute top-1.5 right-1.5 size-2 rounded-full bg-amber-500" aria-hidden="true" />}
              </Button>
            </SheetTrigger>
            <Logo className="size-6" />
            <span className="text-sm font-semibold tracking-tight">OpenACE</span>
          </header>
          <SheetContent
            side="left"
            aria-describedby={undefined}
            className="w-64 gap-0 border-sidebar-border bg-sidebar p-0 text-sidebar-foreground sm:max-w-64"
          >
            <div className="flex h-12 items-center gap-2 px-4">
              <Logo className="size-6" />
              <SheetTitle className="text-sm font-semibold tracking-tight">OpenACE</SheetTitle>
            </div>
            <NavList page={page} onPick={pick} needsYou={needsYou} />
          </SheetContent>
        </Sheet>
        <aside className="hidden w-14 shrink-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground md:flex lg:hidden">
          <div className="flex h-12 items-center justify-center">
            <Logo className="size-6" />
          </div>
          <NavList page={page} onPick={setPage} needsYou={needsYou} compact />
        </aside>
        <aside className="hidden w-56 shrink-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground lg:flex">
          <div className="flex h-12 items-center gap-2 px-5">
            <Logo className="size-6" />
            <span className="text-base font-semibold tracking-tight">OpenACE</span>
          </div>
          <NavList page={page} onPick={setPage} needsYou={needsYou} />
        </aside>
        <main className="relative min-w-0 flex-1 overflow-auto p-4 lg:p-6">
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
