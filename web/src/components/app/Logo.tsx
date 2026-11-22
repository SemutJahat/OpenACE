import { cn } from "@/lib/utils"

// OpenACE mark: a 9:16 video frame with agents orbiting it. Flat colors only.
// Source files live in docs/brand/.
export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="8 11 47 42" className={cn("size-7", className)} aria-hidden="true">
      <circle cx="32" cy="32" r="21" fill="none" stroke="currentColor" strokeOpacity={0.35} strokeWidth={1.5} />
      <rect x="23" y="17" width="18" height="30" rx="4.5" fill="#F38020" />
      <path d="M29 26.5 L29 37.5 L37.5 32 Z" fill="#fff" stroke="#fff" strokeWidth={1.6} strokeLinejoin="round" />
      <circle cx="45.5" cy="15.9" r="4" fill="#FAAE40" />
      <circle cx="50.2" cy="42.5" r="4" fill="#FAAE40" />
      <circle cx="12.3" cy="39.2" r="4" fill="#FAAE40" />
    </svg>
  )
}
