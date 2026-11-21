import { useEffect, useRef } from "react"
import { openEvents, type EventMessage } from "./api"

// Menyambung /api/events dengan reconnect. onOpen dipanggil setiap kali WS terbuka
// (termasuk yang pertama), supaya pemanggil memuat ulang daftar setelah terbuka dan
// perubahan di antara fetch dan open tidak hilang.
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
