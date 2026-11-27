import { cn } from "@/lib/utils"

// OpenACE mark: three 9:16 frames fanned like cards (the crew making one
// piece of content) on a rounded square. Flat colors only.
// Source files live in docs/brand/.
export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 64 64" className={cn("size-7", className)} aria-hidden="true">
      <rect width="64" height="64" rx="15" fill="#FF6A3D" />
      <rect x="23" y="16" width="18" height="30" rx="4" fill="#fff" fillOpacity={0.45} transform="rotate(-18 32 50)" />
      <rect x="23" y="16" width="18" height="30" rx="4" fill="#fff" fillOpacity={0.7} transform="rotate(18 32 50)" />
      <rect x="23" y="16" width="18" height="30" rx="4" fill="#fff" />
      <path d="M29 26 L29 36 L37 31 Z" fill="#FF6A3D" stroke="#FF6A3D" strokeWidth={1.8} strokeLinejoin="round" />
    </svg>
  )
}
