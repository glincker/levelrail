import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { useVisualEffects } from '../../lib/visualEffects'
import { SignedOutHeader } from '../SignedOutHeader'
import { Backdrop } from './Backdrop'
import { OnboardingArt } from './OnboardingArt'
import type { StageLayout } from './onboardingSteps'
import type { OnboardingArtId } from './stepIcons'
import './stage.css'

/** FloatingStage is every screen of the first run: one lifted card over a blurred field, everything else outside it. */
export function FloatingStage({
  art,
  layout = 'art-left',
  actions,
  footer,
  title,
  story,
  intro,
  children,
}: {
  art: OnboardingArtId
  /** On small screens the picture is on top for both sides. */
  layout?: StageLayout
  /** Extra controls next to language and theme. */
  actions?: ReactNode
  footer?: ReactNode
  /** Page heading for screen readers, when the card has none of its own. */
  title?: string
  /** Shown on the picture. */
  story?: ReactNode
  /** Takes the place of the card, which waits hidden behind it. */
  intro?: ReactNode
  children: ReactNode
}) {
  const effects = useVisualEffects()
  return (
    <div
      data-effects={effects}
      data-layout={layout}
      className="onboarding-stage relative isolate flex h-dvh flex-col overflow-clip bg-background pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]"
    >
      <Backdrop scene={art} />
      <SignedOutHeader title={title} actions={actions} />
      <main className="flex min-h-0 flex-1 items-center justify-center px-3">
        {intro}
        <div
          inert={Boolean(intro)}
          className={cn(
            'onboarding-card flex h-full max-h-210 w-full max-w-330 flex-col overflow-hidden rounded-3xl text-card-foreground md:w-[92vw]',
            layout === 'art-right' ? 'md:flex-row-reverse' : 'md:flex-row',
            intro ? 'invisible' : 'onboarding-enter',
          )}
        >
          <OnboardingArt id={art} layout={layout}>
            {story}
          </OnboardingArt>
          <div className="onboarding-side relative flex min-h-0 min-w-0 flex-1 flex-col">
            {children}
          </div>
        </div>
      </main>
      <footer className="mx-auto flex h-9 w-full max-w-330 shrink-0 items-center px-3">
        {footer}
      </footer>
    </div>
  )
}

// ref: 7acd55314498
