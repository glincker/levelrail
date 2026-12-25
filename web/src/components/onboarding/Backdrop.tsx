import { useEffect, useRef } from 'react'
import { useMediaQuery } from '../../hooks/useMediaQuery'
import {
  onboardingArtUrl,
  onboardingVideo,
  type ArtTheme,
} from '../../lib/onboardingArt'
import { isPageVisible } from '../../lib/pageVisibility'
import { useVisualEffects } from '../../lib/visualEffects'
import { useTheme } from '../ThemeProvider'
import { Grain } from './Grain'
import { LightField } from './LightField'
import { ThemedArt } from './ThemedArt'

/** Loop plays the film for one theme, and rests while the tab is in the background. */
function Loop({
  theme,
  sources,
}: {
  theme: ArtTheme
  sources: ReturnType<typeof onboardingVideo>
}) {
  const ref = useRef<HTMLVideoElement>(null)
  useEffect(() => {
    const sync = () => {
      if (!isPageVisible()) ref.current?.pause()
      // A browser that refuses to play keeps the poster.
      else void ref.current?.play().catch(() => undefined)
    }
    if (!isPageVisible()) sync()
    document.addEventListener('visibilitychange', sync)
    return () => document.removeEventListener('visibilitychange', sync)
  }, [])
  return (
    <video
      ref={ref}
      muted
      autoPlay
      loop
      playsInline
      disablePictureInPicture
      tabIndex={-1}
      preload="metadata"
      poster={onboardingArtUrl('backdrop', theme, true)}
      className="size-full object-cover"
    >
      {sources.map((s) => (
        <source key={s.type} src={s.src} type={s.type} />
      ))}
    </video>
  )
}

/** Backdrop is the field behind the card: one calm motion (the loop once it exists, slow light until then), a still picture, or nothing. */
export function Backdrop({ scene }: { scene: string }) {
  const effects = useVisualEffects()
  const quiet = effects !== 'full'
  const { theme } = useTheme()
  const systemDark = useMediaQuery('(prefers-color-scheme: dark)')
  const dark = theme === 'system' ? systemDark : theme !== 'light'
  const shown: ArtTheme = dark ? 'dark' : 'light'
  const sources = quiet ? [] : onboardingVideo('backdrop', shown)
  if (effects === 'simple') return null
  return (
    <div
      aria-hidden="true"
      className="onboarding-field pointer-events-none absolute inset-0 -z-10 overflow-hidden"
    >
      {sources.length > 0 ? (
        <Loop key={shown} theme={shown} sources={sources} />
      ) : (
        <>
          <ThemedArt
            name="backdrop"
            width={1600}
            height={1000}
            className="absolute inset-0 object-cover"
          >
            {null}
          </ThemedArt>
          {quiet ? null : <LightField theme={shown} scene={scene} />}
        </>
      )}
      <div className="onboarding-glow absolute inset-0" />
      <div className="onboarding-vignette absolute inset-0" />
      <Grain />
    </div>
  )
}

// ref: e39bbc4cddac
