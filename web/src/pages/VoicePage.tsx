import { Voice } from "../components/ToolSettings"
import { PageHeader } from "@/components/app/PageHeader"

export default function VoicePage() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Voice" description="Text-to-speech provider and default voices." />
      <Voice />
    </div>
  )
}
