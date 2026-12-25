import { flushSync } from 'react-dom'
import { prefersReducedMotion } from '../../lib/reducedMotion'
import { visualEffects } from '../../lib/visualEffects'
import type { StageLayout } from './onboardingSteps'

let current: ViewTransition | undefined

/** Runs a step change as a directional cross fade where the browser can, and at once where it cannot or must not. */
export function changeStep(
  direction: 'forward' | 'back',
  change: () => void,
  layouts: { from: StageLayout; to: StageLayout },
): void {
  const effects = visualEffects()
  if (
    typeof document.startViewTransition !== 'function' ||
    effects === 'simple' ||
    prefersReducedMotion()
  ) {
    change()
    return
  }
  const root = document.documentElement
  root.dataset.onboardingStep = effects === 'full' ? direction : 'fade'
  const { from, to } = layouts
  // The names of the moving parts depend on this, so it is set before the old state is captured.
  if (from === to) delete root.dataset.onboardingSwap
  else
    root.dataset.onboardingSwap =
      from === 'full' || to === 'full' ? 'full' : 'cross'
  const transition = document.startViewTransition(() => flushSync(change))
  current = transition
  const clear = () => {
    // A newer change may already own the attribute.
    if (current !== transition) return
    delete root.dataset.onboardingStep
    delete root.dataset.onboardingSwap
  }
  // Skipping one animation for the next rejects "ready"; the step itself has changed.
  transition.ready.catch(() => undefined)
  transition.finished.then(clear, clear)
}

const LEAVE_MS = 900

/** Opens the card into the page behind it. navigate gets whether the router should run it as a view transition. */
export function leaveStage(
  navigate: (viewTransition: boolean) => Promise<void>,
): void {
  const still = visualEffects() !== 'full'
  const root = document.documentElement
  if (!still) root.dataset.onboardingLeave = ''
  const clear = () =>
    window.setTimeout(() => delete root.dataset.onboardingLeave, LEAVE_MS)
  navigate(!still).then(clear, clear)
}

// ref: 808839de3e12
