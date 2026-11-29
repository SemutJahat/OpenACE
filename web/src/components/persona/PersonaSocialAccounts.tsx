import type { SocialAccount } from "../../api"
import { PLATFORMS } from "../../social"
import { navigate } from "../../router"
import { PlatformTile } from "@/components/social/SocialAccountCard"
import { Button } from "@/components/ui/button"

/** The accounts linked to a brand, read-only; they are managed on the Social accounts page. */
export function PersonaSocialAccounts({ accounts, onLeave }: { accounts: SocialAccount[]; onLeave: () => void }) {
  return (
    <section aria-labelledby="persona-social" className="mt-3 grid gap-2 rounded-lg border p-3">
      <div className="flex items-center justify-between gap-2">
        <h3 id="persona-social" className="text-sm font-medium">
          Social accounts
        </h3>
        <Button
          type="button"
          variant="link"
          size="xs"
          onClick={() => {
            onLeave()
            navigate({ page: "social" })
          }}
        >
          Manage on Social accounts
        </Button>
      </div>
      {accounts.length === 0 ? (
        <p className="text-sm text-muted-foreground">No account is linked to this brand yet.</p>
      ) : (
        <ul className="grid gap-2">
          {accounts.map((a) => (
            <li key={a.id} className="flex items-center gap-2 text-sm">
              <PlatformTile platform={a.platform} />
              <span className="min-w-0 flex-1 truncate">
                {a.name}
                {a.handle && <span className="text-muted-foreground"> {a.handle}</span>}
              </span>
              <span className="shrink-0 text-xs text-muted-foreground">{PLATFORMS.find((p) => p.id === a.platform)?.label}</span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
