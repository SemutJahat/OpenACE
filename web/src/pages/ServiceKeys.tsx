import { Credentials } from "../components/ToolSettings"
import { PageHeader } from "@/components/app/PageHeader"

export default function ServiceKeys() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Service keys" description="API keys for the services productions call." />
      <Credentials />
    </div>
  )
}
