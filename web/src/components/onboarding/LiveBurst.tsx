import { useVisualEffects } from '../../lib/visualEffects'
import { useOnboardingFlow } from './onboardingContext'
import { useRunApp } from './useRunApp'

const PIECES = Array.from({ length: 24 }, (_, i) => i)

/** LiveBurst is the one celebration: light and paper from the card, once the first app really answers. */
export function LiveBurst() {
  const { run } = useOnboardingFlow()
  const effects = useVisualEffects()
  const { live } = useRunApp(run.app?.name)
  if (effects !== 'full' || !live) return null
  return (
    <div
      aria-hidden="true"
      className="onboarding-burst pointer-events-none fixed inset-0 z-40 overflow-hidden"
    >
      <div className="onboarding-burst-light" />
      {PIECES.map((i) => (
        <i key={i} className="onboarding-paper" />
      ))}
    </div>
  )
}

// ref: a969ba23d4d9
