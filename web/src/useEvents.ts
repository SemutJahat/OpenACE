import { useEffect, useRef } from "react"
import { openEvents, type EventMessage } from "./api"

// Connects to /api/events and reconnects. onOpen is called every time the WS opens
// (the first time too), so the caller reloads its list after it opens and changes
// between the fetch and the open are not lost.
export function useEvents(onMessage: (m: EventMessage) => void, onOpen: () => void) {
  const msgRef = useRef(onMessage)
  const openRef = useRef(onOpen)
  msgRef.current = onMessage
  openRef.current = onOpen

  useEffect(() => {
    let ws: WebSocket | null = null
    let timer: ReturnType<typeof setTimeout> | undefined
    let closed = false
    const connect = () => {
      ws = openEvents(
        (m) => msgRef.current(m),
        () => openRef.current(),
      )
      ws.onclose = () => {
        if (!closed) timer = setTimeout(connect, 2000)
      }
    }
    connect()
    return () => {
      closed = true
      clearTimeout(timer)
      if (ws) {
        ws.onclose = null
        ws.close()
      }
    }
  }, [])
}
