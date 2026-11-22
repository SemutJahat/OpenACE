/** Selector of the xterm host element (see components/Terminal.tsx). */
export const TERMINAL_SELECTOR = '[data-slot="terminal"]'

/**
 * True when an event target sits inside a Terminal. Sheets use it to ignore Escape
 * pressed in the terminal, which agent CLIs use to interrupt.
 */
export function isInsideTerminal(target: EventTarget | null): boolean {
  const closest = (target as { closest?: unknown } | null)?.closest
  if (typeof closest !== "function") return false
  return closest.call(target, TERMINAL_SELECTOR) != null
}
