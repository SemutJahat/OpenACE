import YouTubeSettings from "../components/YouTubeSettings"
import { PageHeader } from "@/components/app/PageHeader"

export default function Social() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Social accounts" description="Connect the accounts productions publish to." />
      <YouTubeSettings />
    </div>
  )
}
