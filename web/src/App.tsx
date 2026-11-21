import type React from "react"
import { useState } from "react"
import Productions from "./pages/Productions"
import Agents from "./pages/Agents"
import Sessions from "./pages/Sessions"
import Assets from "./pages/Assets"
import Teams from "./pages/Teams"
import Roles from "./pages/Roles"
import Skills from "./pages/Skills"
import Gallery from "./pages/Gallery"

const PAGES = [
  { id: "productions", label: "Produksi" },
  { id: "gallery", label: "Galeri" },
  { id: "assets", label: "Aset" },
  { id: "teams", label: "Team" },
  { id: "roles", label: "Peran" },
  { id: "skills", label: "Skill" },
  { id: "agents", label: "Agent" },
  { id: "sessions", label: "Sesi" },
] as const

type Page = (typeof PAGES)[number]["id"]

const VIEWS: Record<Page, () => React.ReactElement> = {
  productions: Productions,
  gallery: Gallery,
  assets: Assets,
  teams: Teams,
  roles: Roles,
  skills: Skills,
  agents: Agents,
  sessions: Sessions,
}

export default function App() {
  const [page, setPage] = useState<Page>("productions")
  const View = VIEWS[page]
  return (
    <div className="app">
      <nav className="nav">
        <h1>OpenACE</h1>
        {PAGES.map((p) => (
          <button key={p.id} className={page === p.id ? "active" : ""} onClick={() => setPage(p.id)}>
            {p.label}
          </button>
        ))}
      </nav>
      <main className="main">
        <View />
      </main>
    </div>
  )
}
