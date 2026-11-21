import { useState } from "react"
import Agents from "./pages/Agents"
import Sessions from "./pages/Sessions"

type Page = "agents" | "sessions"

export default function App() {
  const [page, setPage] = useState<Page>("sessions")
  return (
    <div className="app">
      <nav className="nav">
        <h1>OpenACE</h1>
        <button className={page === "agents" ? "active" : ""} onClick={() => setPage("agents")}>
          Agent
        </button>
        <button className={page === "sessions" ? "active" : ""} onClick={() => setPage("sessions")}>
          Sesi
        </button>
      </nav>
      <main className="main">{page === "agents" ? <Agents /> : <Sessions />}</main>
    </div>
  )
}
