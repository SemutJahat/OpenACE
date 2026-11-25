import type { Prereqs } from "./api"

export type NodeAction = "install" | "update" | null

// nodeAction is what the Node button offers: "install" when no Node 18+ is
// found, "update" when the managed Node is not the version OpenACE wants,
// else nothing. The server leaves node.version empty for a missing or
// too-old Node.
export function nodeAction(p: Pick<Prereqs, "node">): NodeAction {
  const n = p.node
  const major = Number(/^v(\d+)\./.exec(n.version)?.[1] ?? 0)
  if (!n.path || major < 18) return "install"
  if (n.managed && n.version !== n.wanted) return "update"
  return null
}
