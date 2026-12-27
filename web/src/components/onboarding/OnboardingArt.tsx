import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import type { StageLayout } from './onboardingSteps'
import type { OnboardingArtId } from './stepIcons'
import { ThemedArt } from './ThemedArt'

// These scenes are rendered on a plinth of their own.
const OWN_PLINTH: readonly OnboardingArtId[] = ['account', 'signin']

// The hub and the time zone step have no scene of their own.
const SCENES: Partial<Record<OnboardingArtId, string>> = {
  extras: 'extensions',
  timezone: 'updates',
}

const FRAME: Record<StageLayout, string> = {
  'art-left': 'h-32 w-full shrink-0 md:h-auto md:w-2/5 md:pr-0 lg:w-[45%]',
  'art-right': 'h-32 w-full shrink-0 md:h-auto md:w-2/5 md:pl-0 lg:w-[45%]',
  full: 'absolute inset-0',
}

/** OnboardingArt stands the scene of one step (4:5) on a lit, framed stage; the stage alone shows when a file is missing. */
export function OnboardingArt({
  id,
  layout,
  children,
}: {
  id: OnboardingArtId
  layout: StageLayout
  /** Shown on the stage in front of the scene. */
  children?: ReactNode
}) {
  const full = layout === 'full'
  // Lifted off the floor of a full card, where the title and the action stand.
  const place = full
    ? 'absolute inset-x-0 top-12 bottom-40'
    : 'absolute inset-0'
  const fit = full ? 'object-contain' : 'object-cover md:object-contain'
  return (
    <div
      aria-hidden="true"
      data-art={id}
      className={cn(
        'onboarding-art p-2 md:p-3',
        FRAME[layout],
        // Its tiles need the whole height of a phone.
        id === 'extras' && 'max-md:hidden',
      )}
    >
      <div className="onboarding-scene relative size-full overflow-hidden rounded-2xl">
        <div className="onboarding-scene-light" />
        {full ? (
          <div className="onboarding-halo">
            <i />
            <i />
            <i />
          </div>
        ) : null}
        {OWN_PLINTH.includes(id) ? null : (
          <div className={place}>
            <ThemedArt name="stage" width={1248} height={1560} className={fit}>
              {null}
            </ThemedArt>
          </div>
        )}
        <div className={cn('onboarding-picture', place)}>
          <ThemedArt
            name={SCENES[id] ?? id}
            width={1248}
            height={1560}
            className={fit}
          >
            {null}
          </ThemedArt>
        </div>
        <div className="onboarding-scene-edge" />
        {full ? <div className="onboarding-floor" /> : null}
        <div
          className={
            full ? 'absolute inset-x-0 top-16 bottom-56' : 'absolute inset-0'
          }
        >
          {children}
        </div>
      </div>
    </div>
  )
}

// ref: 2b3b57e6afef
