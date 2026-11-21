import { useState } from "react"
import Productions from "./pages/Productions"
import Agents from "./pages/Agents"
import Sessions from "./pages/Sessions"

type Page = "productions" | "agents" | "sessions"

export default function App() {
  const [page, setPage] = useState<Page>("productions")
  return (
    <div className="app">
      <nav className="nav">
        <h1>OpenACE</h1>
        <button className={page === "productions" ? "active" : ""} onClick={() => setPage("productions")}>
          Produksi
        </button>
        <button className={page === "agents" ? "active" : ""} onClick={() => setPage("agents")}>
          Agent
        </button>
        <button className={page === "sessions" ? "active" : ""} onClick={() => setPage("sessions")}>
          Sesi
        </button>
      </nav>
      <main className="main">{page === "productions" ? <Productions /> : page === "agents" ? <Agents /> : <Sessions />}</main>
    </div>
  )
}
