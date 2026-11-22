import { Progress } from "@/components/ui/progress"
import { progressLabel } from "../board"

/** Tool progress (render, fetch, transcribe): label above a shadcn Progress bar. */
export default function ProgressBar({ stage, percent }: { stage: string; percent: number }) {
  const value = Math.min(100, Math.max(0, percent))
  const label = progressLabel(stage, percent)
  return (
    <div className="my-1 flex flex-col gap-1">
      <span className="text-xs text-muted-foreground tabular-nums">{label}</span>
      <Progress value={value} aria-label={label} className="h-1.5" />
    </div>
  )
}
