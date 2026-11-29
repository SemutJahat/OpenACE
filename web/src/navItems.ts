import {
  ArchiveIcon,
  BarChartIcon,
  BlendingModeIcon,
  CalendarIcon,
  ComponentInstanceIcon,
  FileTextIcon,
  IdCardIcon,
  ImageIcon,
  LayersIcon,
  LightningBoltIcon,
  LockClosedIcon,
  MagicWandIcon,
  MixerHorizontalIcon,
  PersonIcon,
  Share1Icon,
  SpeakerLoudIcon,
  UploadIcon,
  VideoIcon,
} from "@radix-ui/react-icons"
import type { Page } from "./router"
import type { StatusIcon } from "./statusMeta"

export const NAV: { group: string; items: { id: Page; label: string; icon: StatusIcon }[] }[] = [
  {
    group: "Work",
    items: [
      { id: "productions", label: "Productions", icon: VideoIcon },
      { id: "gallery", label: "Gallery", icon: ImageIcon },
      { id: "planner", label: "Content Planner", icon: CalendarIcon },
    ],
  },
  {
    group: "Brand",
    items: [{ id: "personas", label: "Personas", icon: PersonIcon }],
  },
  {
    group: "Master Data",
    items: [
      { id: "copywriting", label: "Copywriting", icon: FileTextIcon },
      { id: "visual", label: "Visual", icon: BlendingModeIcon },
    ],
  },
  {
    group: "Crew",
    items: [
      { id: "roles", label: "Roles", icon: IdCardIcon },
      { id: "teams", label: "Teams", icon: LayersIcon },
      { id: "skills", label: "Skills", icon: LightningBoltIcon },
      { id: "assets", label: "Assets", icon: ArchiveIcon },
    ],
  },
  {
    group: "AI",
    items: [
      { id: "agents", label: "Agents", icon: MixerHorizontalIcon },
      { id: "quota", label: "Quota", icon: BarChartIcon },
      { id: "keys", label: "Service keys", icon: LockClosedIcon },
    ],
  },
  {
    group: "Media",
    items: [
      { id: "image-engines", label: "Image engines", icon: MagicWandIcon },
      { id: "voice", label: "Voice", icon: SpeakerLoudIcon },
      { id: "video-tools", label: "Video tools", icon: ComponentInstanceIcon },
    ],
  },
  {
    group: "Publish",
    items: [
      { id: "social", label: "Social accounts", icon: Share1Icon },
      { id: "drive", label: "Google Drive", icon: UploadIcon },
    ],
  },
]
