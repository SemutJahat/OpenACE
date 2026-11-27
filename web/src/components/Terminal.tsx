import { useEffect, useRef } from "react"
import { Terminal as XTerm } from "@xterm/xterm"
import { FitAddon } from "@xterm/addon-fit"
import "@xterm/xterm/css/xterm.css"
import { closeMessage, encodeInput, encodeResize, openTerm } from "../api"

export default function Terminal({ sessionId }: { sessionId: string }) {
  const host = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = host.current
    if (!el) return
    const term = new XTerm({ cursorBlink: true, fontSize: 13, convertEol: false })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    try {
      fit.fit()
    } catch {
      /* element is not visible yet (e.g. a hidden tab) */
    }

    const ws = openTerm(sessionId)
    const send = (msg: string) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(msg)
    }
    ws.onopen = () => send(encodeResize(term.cols, term.rows))
    ws.onmessage = (e) => {
      if (e.data instanceof ArrayBuffer) term.write(new Uint8Array(e.data))
      else term.write(String(e.data))
    }
    ws.onclose = (ev) => term.write(`\r\n${closeMessage(ev.code)}\r\n`)

    const dataSub = term.onData((d) => send(encodeInput(d)))
    const resizeSub = term.onResize(({ cols, rows }) => send(encodeResize(cols, rows)))
    const ro = new ResizeObserver(() => {
      try {
        fit.fit()
      } catch {
        /* element is not visible yet */
      }
    })
    ro.observe(el)

    return () => {
      ro.disconnect()
      dataSub.dispose()
      resizeSub.dispose()
      ws.onclose = null
      ws.close()
      term.dispose()
    }
  }, [sessionId])

  return <div data-slot="terminal" className="min-h-0 flex-1 overflow-hidden rounded-md border bg-black p-1.5" ref={host} />
}
