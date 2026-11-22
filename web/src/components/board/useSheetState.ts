import { useCallback, useEffect, useRef, useState } from "react"

/** How long the Sheet's close animation runs (SheetContent uses duration-300). */
const CLOSE_MS = 320

/**
 * Open/close state for a panel in a Sheet. The panel stays mounted while the
 * Sheet slides out, then unmounts, so its data loads and event socket only
 * live while it is in use.
 */
export function useSheetState() {
  const [open, setOpen] = useState(false)
  const [mounted, setMounted] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  useEffect(() => () => clearTimeout(timer.current), [])

  const show = useCallback(() => {
    clearTimeout(timer.current)
    setMounted(true)
    setOpen(true)
  }, [])

  const hide = useCallback(() => {
    setOpen(false)
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setMounted(false), CLOSE_MS)
  }, [])

  return { open, mounted, show, hide }
}
