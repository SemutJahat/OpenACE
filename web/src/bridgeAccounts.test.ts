import { describe, expect, test } from "vitest"
import type { BridgeAccount } from "./api"
import { isAbort, loginHint, quotaLine, statusLine } from "./bridgeAccounts"

const fmt = (iso: string) => `<${iso}>`
const acct = (over: Partial<BridgeAccount>): BridgeAccount => ({
  id: "a1", label: "Main", email: "me@example.com", status: "ready", reason: "", models: [], quota: [], enabled: true, cooldowns: [], ...over,
})

describe("statusLine", () => {
  test("ready", () => {
    expect(statusLine(acct({}), fmt)).toBe("Ready")
  })

  test("resting uses the exhausted window's reset and the account's reason", () => {
    const a = acct({
      status: "resting",
      reason: "5h window used up",
      quota: [
        { label: "5h window", remaining: 0, total: 100, resetAt: "T1" },
        { label: "Weekly pool", remaining: 40, total: 100, resetAt: "T9" },
      ],
    })
    expect(statusLine(a, fmt)).toBe("Resting until <T1> (5h window used up)")
  })

  test("resting without a reason falls back to the entry label", () => {
    const a = acct({ status: "resting", quota: [{ label: "5h window", remaining: 0, total: 100, resetAt: "T1" }] })
    expect(statusLine(a, fmt)).toBe("Resting until <T1> (5h window used up)")
  })

  test("two exhausted windows: the latest reset wins", () => {
    const a = acct({
      status: "resting",
      reason: "weekly pool used up",
      quota: [
        { label: "5h window", remaining: 0, total: 100, resetAt: "2026-11-28T10:00:00Z" },
        { label: "Weekly pool", remaining: 0, total: 100, resetAt: "2026-12-01T10:00:00Z" },
      ],
    })
    expect(statusLine(a, fmt)).toBe("Resting until <2026-12-01T10:00:00Z> (weekly pool used up)")
  })

  test("cooldown only: the earliest cooldown wins", () => {
    const a = acct({
      status: "resting",
      reason: "gemini-3-pro cooldown",
      quota: [
        { label: "gemini-3-pro cooldown", remaining: 0, total: 0, resetAt: "2026-11-28T12:00:00Z" },
        { label: "gemini-3-flash cooldown", remaining: 0, total: 0, resetAt: "2026-11-28T11:00:00Z" },
      ],
    })
    expect(statusLine(a, fmt)).toBe("Resting until <2026-11-28T11:00:00Z> (gemini-3-pro cooldown)")
  })

  test("resting with no usable entry", () => {
    expect(statusLine(acct({ status: "resting", reason: "unknown" }), fmt)).toBe("Resting (unknown)")
  })

  test("needs sign-in and blocked show the reason", () => {
    expect(statusLine(acct({ status: "needs_sign_in", reason: "Session expired" }), fmt)).toBe("Needs sign-in (Session expired)")
    expect(statusLine(acct({ status: "blocked", reason: "Account disabled" }), fmt)).toBe("Blocked (Account disabled)")
  })
})

describe("quotaLine", () => {
  test("real window", () => {
    expect(quotaLine({ label: "5h window", remaining: 30, total: 100, resetAt: "T2" }, fmt)).toBe("5h window 30/100, resets <T2>")
  })
  test("cooldown", () => {
    expect(quotaLine({ label: "gemini-3-pro cooldown", remaining: 0, total: 0, resetAt: "T3" }, fmt)).toBe(
      "gemini-3-pro cooldown until <T3>",
    )
  })
})

describe("isAbort", () => {
  test("recognises a fetch abort", () => {
    expect(isAbort(new DOMException("signal is aborted without reason", "AbortError"))).toBe(true)
    expect(isAbort(Object.assign(new Error("x"), { name: "AbortError" }))).toBe(true)
  })
  test("other errors are not aborts", () => {
    expect(isAbort(new Error("HTTP 500"))).toBe(false)
    expect(isAbort("AbortError")).toBe(false)
  })
})

describe("loginHint", () => {
  test("listening: the page updates by itself", () => {
    expect(loginHint(true)).toBe("Finish signing in in your browser. This page updates by itself.")
  })

  test("port busy: asks for the address pasted back", () => {
    expect(loginHint(false)).toBe(
      "Port 51121 is busy, so OpenACE cannot catch the sign-in by itself. After you sign in, copy the address of the page you land on and paste it below.",
    )
  })
})
