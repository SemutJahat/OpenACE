import type { ReactNode } from "react"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

const NONE = "__none__"

/** Label di atas satu kontrol form. */
export function LibraryField({ label, hint, htmlFor, children }: { label: ReactNode; hint?: ReactNode; htmlFor?: string; children: ReactNode }) {
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={htmlFor}>{label}</Label>
      {children}
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  )
}

/** Select yang boleh bernilai kosong ("") lewat opsi `emptyLabel`; Radix melarang item bernilai kosong. */
export function LibrarySelect({
  value,
  onChange,
  options,
  emptyLabel,
  ariaLabel,
  id,
  size,
  className,
}: {
  value: string
  onChange: (v: string) => void
  options: { value: string; label: string }[]
  emptyLabel?: string
  ariaLabel?: string
  id?: string
  size?: "sm" | "default"
  className?: string
}) {
  const known = value === "" || options.some((o) => o.value === value)
  return (
    <Select value={value === "" && emptyLabel ? NONE : value} onValueChange={(v) => onChange(v === NONE ? "" : v)}>
      <SelectTrigger id={id} size={size} aria-label={ariaLabel} className={className ?? "w-full"}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {emptyLabel && <SelectItem value={NONE}>{emptyLabel}</SelectItem>}
        {!known && <SelectItem value={value}>{value}</SelectItem>}
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
