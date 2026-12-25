// Resolved at build time, so art that is not there simply has no address.
const FILES = import.meta.glob<string>(
  '../assets/onboarding/*.{webp,webm,mp4}',
  { eager: true, query: '?url', import: 'default' },
)

export type ArtTheme = 'light' | 'dark'

const file = (name: string): string | undefined =>
  FILES[`../assets/onboarding/${name}`]

/** The animated picture where there is one, else its still; only the still when nothing may move. */
export function onboardingArtUrl(
  name: string,
  theme: ArtTheme,
  still: boolean,
): string | undefined {
  const quiet = file(`${name}-${theme}-still.webp`)
  return still ? quiet : (file(`${name}-${theme}.webp`) ?? quiet)
}

const VIDEO_TYPES = ['webm', 'mp4'] as const

export function onboardingVideo(name: string, theme: ArtTheme) {
  return VIDEO_TYPES.flatMap((type) => {
    const src = file(`${name}-${theme}.${type}`)
    return src ? [{ src, type: `video/${type}` }] : []
  })
}

/** Fetches the picture of the next step for the theme on screen; low priority, so the current one comes first. */
export function preloadArt(name: string): void {
  const theme = document.documentElement.classList.contains('dark')
    ? 'dark'
    : 'light'
  const src = onboardingArtUrl(name, theme, false)
  if (!src) return
  const image = new Image()
  image.fetchPriority = 'low'
  image.src = src
}

// ref: 3d86698622f2
