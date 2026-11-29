import ClonerPrereqs from "../components/ClonerPrereqs"
import RemotionSetup from "../components/RemotionSetup"
import { PageHeader } from "@/components/app/PageHeader"

export default function VideoTools() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Video tools" description="Remotion for rendering and the tools that download source videos." />
      <RemotionSetup />
      <ClonerPrereqs />
    </div>
  )
}
