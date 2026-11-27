---
name: platform-specs
description: "Use when you need the duration limits, ratios, sizes, and caption lengths per platform (TikTok, Instagram Reels, YouTube Shorts, Facebook Reels, carousel) before writing or rendering."
---
# Platform specs

These numbers are practical guidelines, not promises from the platforms. Platforms can change them; if the owner gives other numbers, follow the owner.

## Vertical video
| Platform | Ratio and resolution | Suggested duration | Maximum duration | Caption |
|---|---|---|---|---|
| TikTok | 9:16, 1080x1920 | 21-45 seconds | 10 minutes | about 2,200 characters |
| Instagram Reels | 9:16, 1080x1920 | 15-30 seconds | 3 minutes | 2,200 characters, max 30 hashtags |
| YouTube Shorts | 9:16, 1080x1920 | 30-55 seconds | 3 minutes | title 100 characters |
| Facebook Reels | 9:16, 1080x1920 | 15-30 seconds | 90 seconds | 2,200 characters |

## Carousel
| Platform | Ratio and resolution | Number of slides | Caption |
|---|---|---|---|
| Instagram | 4:5, 1080x1350 | 2-20, ideal 6-10 | 2,200 characters |
| LinkedIn | 1:1 or 4:5 | ideal 6-10 | about 3,000 characters |

## Video technical
- H.264 codec, AAC audio, 30 fps, file size under 100 MB.
- Safe area: keep 150 px at the top, 250 px at the bottom, and 80 px left and right free of important text because they are covered by the app interface.
- On-screen text at least 48 px with 4.5:1 contrast.
- Subtitles are always on: many people watch without sound.

## How to use
1. Ask for or read the target platform in the brief. If none is named, use the strictest limit (Reels, 30 seconds).
2. Scriptwriter: the total `durationSec` in the storyboard must be under the suggested duration.
3. Composer: render to the resolution and ratio in the table.
4. Publisher: write the caption under the character limit, with the hook in the first 125 characters.

Save a summary of the choices in the report note: `openace report --outcome done --note "target TikTok 9:16, 35 seconds"`.
