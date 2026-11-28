import { ImageEngines } from "../components/ToolSettings"
import { PageHeader } from "@/components/app/PageHeader"

export default function ImageEnginesPage() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Image engines" description="Engines that generate images and the keys they need." />
      <ImageEngines />
    </div>
  )
}
