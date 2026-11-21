import { useEffect, useState } from "react"
import { getAsset, type AssetInfo } from "./api"
import { isImageFile } from "./assets"

/** Peta "id@versi" → nama berkas gambar pertama dari versi itu ("" kalau tidak ada). */
export function useAssetThumbs(assets: AssetInfo[]): Record<string, string> {
  const [thumbs, setThumbs] = useState<Record<string, string>>({})
  useEffect(() => {
    let live = true
    const missing = assets.filter((a) => thumbs[thumbKey(a)] === undefined)
    if (missing.length === 0) return
    Promise.all(
      missing.map(async (a) => {
        try {
          const d = await getAsset(a.id)
          const v = (d.versions ?? []).find((x) => x.version === a.version)
          return [thumbKey(a), (v?.files ?? []).find(isImageFile) ?? ""] as const
        } catch {
          return [thumbKey(a), ""] as const
        }
      }),
    ).then((entries) => live && setThumbs((cur) => ({ ...cur, ...Object.fromEntries(entries) })))
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [assets])
  return thumbs
}

export const thumbKey = (a: AssetInfo) => `${a.id}@${a.version}`
