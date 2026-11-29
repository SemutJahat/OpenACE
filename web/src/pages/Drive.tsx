import GoogleDriveSettings from "../components/GoogleDriveSettings"
import { PageHeader } from "@/components/app/PageHeader"

export default function Drive() {
  return (
    <div data-ui className="space-y-4">
      <PageHeader title="Google Drive" description="Archive finished productions to Google Drive." />
      <GoogleDriveSettings />
    </div>
  )
}
