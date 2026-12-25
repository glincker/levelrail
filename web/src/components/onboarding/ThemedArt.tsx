import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { onboardingArtUrl } from '../../lib/onboardingArt'
import { useVisualEffects } from '../../lib/visualEffects'

/** ThemedArt loads one picture for the current theme, a still unless effects are full, and the fallback when a file is missing. */
export function ThemedArt({
  name,
  width,
  height,
  className,
  children,
}: {
  name: string
  width: number
  height: number
  className?: string
  /** Shown until the files exist, or when one fails to load. */
  children: ReactNode
}) {
  const still = useVisualEffects() !== 'full'
  const [failed, setFailed] = useState<string>()
  const light = onboardingArtUrl(name, 'light', still)
  const dark = onboardingArtUrl(name, 'dark', still)
  if (!light || !dark || failed === name) return children
  return (['light', 'dark'] as const).map((theme) => (
    <img
      key={`${name}-${theme}`}
      src={theme === 'light' ? light : dark}
      alt=""
      width={width}
      height={height}
      // Lazy and not displayed, so the other theme's file is never fetched.
      loading="lazy"
      decoding="async"
      onError={() => setFailed(name)}
      className={cn(
        'size-full',
        theme === 'light' ? 'dark:hidden' : 'hidden dark:block',
        className,
      )}
    />
  ))
}

// ref: 62b94757fe8b
