import { useEffect, useRef, useState } from "react"
import { getAsset, type AssetInfo } from "./api"
import { isImageFile } from "./assets"

export const thumbKey = (a: AssetInfo) => `${a.id}@${a.version}`

/** Peta "id@versi" → nama berkas gambar pertama dari versi itu ("" kalau tidak ada). */
export function useAssetThumbs(assets: AssetInfo[]): Record<string, string> {
  const [thumbs, setThumbs] = useState<Record<string, string>>({})
  const requested = useRef(new Set<string>())
  // kunci stabil: efek tidak berulang hanya karena identitas array berganti
  const sig = assets.map(thumbKey).join("|")
  useEffect(() => {
    const missing = assets.filter((a) => !requested.current.has(thumbKey(a)))
    if (missing.length === 0) return
    missing.forEach((a) => requested.current.add(thumbKey(a)))
    Promise.all(
      missing.map(async (a) => {
        try {
          const d = await getAsset(a.id)
          const v = (d.versions ?? []).find((x) => x.version === a.version)
          return [thumbKey(a), (v?.files ?? []).find(isImageFile) ?? ""] as const
        } catch {
          requested.current.delete(thumbKey(a)) // boleh dicoba lagi nanti
          return null
        }
      }),
    ).then((entries) => {
      const ok = entries.filter((e): e is readonly [string, string] => e !== null)
      if (ok.length) setThumbs((cur) => ({ ...cur, ...Object.fromEntries(ok) }))
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sig])
  return thumbs
}
