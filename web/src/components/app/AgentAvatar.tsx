import { Avatar, AvatarFallback } from "@/components/ui/avatar"
import { cn } from "@/lib/utils"

const COLORS = [
  "bg-blue-500/20 text-blue-300",
  "bg-emerald-500/20 text-emerald-300",
  "bg-amber-500/20 text-amber-300",
  "bg-violet-500/20 text-violet-300",
  "bg-rose-500/20 text-rose-300",
  "bg-cyan-500/20 text-cyan-300",
  "bg-orange-500/20 text-orange-300",
  "bg-fuchsia-500/20 text-fuchsia-300",
  "bg-lime-500/20 text-lime-300",
  "bg-sky-500/20 text-sky-300",
]

/** Up to two letters: the first letter of the first two words, or the first two letters of one word. */
export function initials(name: string): string {
  const words = name.trim().split(/[\s_\-./]+/).filter(Boolean)
  if (words.length === 0) return "?"
  const s = words.length === 1 ? words[0].slice(0, 2) : words[0][0] + words[1][0]
  return s.toUpperCase()
}

/** A stable color class pair for a name (same name, same color). */
export function avatarColor(name: string): string {
  let h = 0
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)!) >>> 0
  return COLORS[h % COLORS.length]
}

export interface AgentAvatarProps {
  /** Profile or agent name; drives both the initials and the color. */
  name: string
  /** sm = 24px, default = 32px, lg = 40px. */
  size?: "sm" | "default" | "lg"
  className?: string
}

/** Initials of a profile/agent name in a circle whose color is derived from the name. */
export function AgentAvatar({ name, size = "default", className }: AgentAvatarProps) {
  return (
    <Avatar size={size} className={className} title={name}>
      <AvatarFallback className={cn("font-medium", size === "sm" ? "text-[10px]" : "text-xs", avatarColor(name))}>
        {initials(name)}
      </AvatarFallback>
    </Avatar>
  )
}
