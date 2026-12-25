import type { OnboardingFlowValue } from './onboardingContext'

/** flowValue is a flow that records nothing, for steps that read it. */
export function flowValue(
  patch: Partial<OnboardingFlowValue> = {},
): OnboardingFlowValue {
  return {
    run: {},
    intent: 'code',
    recommended: 'code',
    draft: {},
    setDraft: () => undefined,
    update: () => undefined,
    goTo: () => undefined,
    ...patch,
  }
}

// ref: 4fbd763c3f7d
