import { cn } from "@/lib/utils"

export interface ProgressRingProps {
  /** 0–100; clamped. Only pass a real progress value, never a made-up one. */
  value: number
  /** Diameter in px. Default 20. */
  size?: number
  /** Ring thickness in px. Default 2.5. */
  strokeWidth?: number
  /** Accessible name, e.g. progressLabel(stage, percent). */
  label?: string
  /** The ring takes the current text color: set it with a text-* class (default text-blue-400). */
  className?: string
}

/** A small SVG progress ring. */
export function ProgressRing({ value, size = 20, strokeWidth = 2.5, label, className }: ProgressRingProps) {
  const v = Math.min(100, Math.max(0, Number.isFinite(value) ? value : 0))
  const r = (size - strokeWidth) / 2
  const c = 2 * Math.PI * r
  return (
    <svg
      data-slot="progress-ring"
      width={size}
      height={size}
      viewBox={`0 0 ${size} ${size}`}
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(v)}
      aria-label={label}
      className={cn("shrink-0 -rotate-90 text-blue-400", className)}
    >
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="currentColor" strokeOpacity={0.2} strokeWidth={strokeWidth} />
      <circle
        cx={size / 2}
        cy={size / 2}
        r={r}
        fill="none"
        stroke="currentColor"
        strokeWidth={strokeWidth}
        strokeLinecap="round"
        strokeDasharray={c}
        strokeDashoffset={c * (1 - v / 100)}
        className="transition-[stroke-dashoffset] duration-300"
      />
    </svg>
  )
}
