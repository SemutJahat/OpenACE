import { describe, expect, it } from "vitest"
import type { NodeStatus } from "./api"
import { nodeAction } from "./prereqs"

const node = (o: Partial<NodeStatus>): { node: NodeStatus } => ({
  node: { path: "", version: "", managed: false, wanted: "v26.13.1", state: "absent", log: [], ...o },
})

describe("nodeAction", () => {
  it("installs when Node is missing", () => {
    expect(nodeAction(node({}))).toBe("install")
  })
  it("installs when Node is older than 18 (server reports no version)", () => {
    expect(nodeAction(node({ path: "/usr/bin/node", version: "" }))).toBe("install")
    expect(nodeAction(node({ path: "/usr/bin/node", version: "v16.20.0" }))).toBe("install")
  })
  it("updates a managed Node that is not the wanted version", () => {
    expect(nodeAction(node({ path: "/h/bin/node/bin/node", managed: true, version: "v22.1.0", state: "ready" }))).toBe("update")
  })
  it("offers nothing for a matching managed Node or a system Node 18+", () => {
    expect(nodeAction(node({ path: "/h/bin/node/bin/node", managed: true, version: "v26.13.1", state: "ready" }))).toBeNull()
    expect(nodeAction(node({ path: "/usr/bin/node", version: "v20.1.0", state: "ready" }))).toBeNull()
  })
})
