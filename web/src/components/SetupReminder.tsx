import { toast } from "sonner"
import { Cross2Icon, InfoCircledIcon } from "@radix-ui/react-icons"
import { dismissReminder } from "../api"
import { openSetup } from "../nav"
import { commandLinkText, reminderText, type SetupStep } from "../setup"
import { Button } from "@/components/ui/button"
import { TONE_TEXT } from "../statusMeta"

/**
 * One line per setup step left undone, above the page content, and one that
 * cannot be dismissed while agents' `openace` command is not set up.
 */
export default function SetupReminder({
  reminders,
  commandLinkError,
  onChanged,
}: {
  reminders: SetupStep[]
  commandLinkError: string
  onChanged: () => void
}) {
  if (reminders.length === 0 && !commandLinkError) return null

  async function dismiss(step: SetupStep) {
    try {
      await dismissReminder(step)
      onChanged()
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  return (
    <ul data-slot="setup-reminder" className="mb-4 divide-y rounded-md border border-amber-500/30 bg-amber-500/5" aria-label="Pengingat setup">
      {commandLinkError && (
        <li className="flex items-center gap-3 px-3 py-1.5 text-sm">
          <InfoCircledIcon className={`size-4 shrink-0 ${TONE_TEXT.warning}`} />
          <span className="min-w-0 flex-1">{commandLinkText(commandLinkError)}</span>
        </li>
      )}
      {reminders.map((step) => (
        <li key={step} className="flex items-center gap-3 px-3 py-1.5 text-sm">
          <InfoCircledIcon className={`size-4 shrink-0 ${TONE_TEXT.warning}`} />
          <span className="min-w-0 flex-1">{reminderText(step)}</span>
          <Button size="sm" variant="outline" onClick={() => openSetup(step)}>
            Bereskan
          </Button>
          <Button size="icon-sm" variant="ghost" aria-label="Tutup pengingat" title="Tutup" onClick={() => dismiss(step)}>
            <Cross2Icon />
          </Button>
        </li>
      ))}
    </ul>
  )
}
