import { progressLabel } from "../board"

export default function ProgressBar({ stage, percent }: { stage: string; percent: number }) {
  return (
    <div className="progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
      <div className="progress-fill" style={{ width: `${Math.min(100, Math.max(0, percent))}%` }} />
      <span className="progress-label">{progressLabel(stage, percent)}</span>
    </div>
  )
}
