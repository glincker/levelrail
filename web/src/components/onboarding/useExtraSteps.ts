import { useQuery } from '@tanstack/react-query'
import { isFeatureVisible } from '../../lib/experimental'
import { devModeQueryOptions } from '../../queries/devMode'
import { OPTIONAL_STEPS, type OnboardingStepId } from './onboardingSteps'

/** useExtraSteps is what the hub offers here; extensions are left out while the plugins feature is off. */
export function useExtraSteps(): readonly OnboardingStepId[] {
  const { data } = useQuery(devModeQueryOptions())
  // Kept until the answer is in, or coming back to that step would leave it.
  const plugins = !data || isFeatureVisible('plugins', data.experimental)
  return OPTIONAL_STEPS.filter((s) => s !== 'extensions' || plugins)
}

// ref: 9d451a2c9eb0
