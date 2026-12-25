import { useQuery } from '@tanstack/react-query'
import type { OnboardingIntent } from '../../lib/onboardingRun'
import { intentForMode } from '../../lib/usage/modes'
import { modeSuggestionQueryOptions } from '../../queries/modeSuggestion'

export function useRecommendedIntent(root: boolean): OnboardingIntent {
  const { data } = useQuery(modeSuggestionQueryOptions(root))
  return intentForMode(data?.mode)
}

// ref: be7695121fac
