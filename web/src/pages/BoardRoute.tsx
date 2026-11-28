import { useEffect, useState } from "react"
import { listProfiles, type Profile } from "../api"
import { goBack } from "../router"
import { Skeleton } from "@/components/ui/skeleton"
import Board from "./Board"

/** The #/board/<id> route: loads the profiles the board needs, then shows the board. */
export default function BoardRoute({ id }: { id: string }) {
  const [profiles, setProfiles] = useState<Profile[] | null>(null)
  useEffect(() => {
    let cancelled = false
    listProfiles()
      .then((p) => !cancelled && setProfiles(p ?? []))
      .catch(() => !cancelled && setProfiles([])) // the board shows its own load errors
    return () => {
      cancelled = true
    }
  }, [])
  if (!profiles) return <Skeleton data-ui className="h-64 w-full rounded-xl" />
  return <Board productionId={id} profiles={profiles} onBack={() => goBack()} />
}
