import { BridgeAccounts } from "../components/BridgeAccounts"
import { PageHeader } from "@/components/app/PageHeader"

export default function Quota() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Quota" description="Gemini bridge accounts and how much of their quota is left." />
      <BridgeAccounts />
    </div>
  )
}
