import { useQuery } from '@tanstack/react-query'
import type { OnboardingIntent } from '../../lib/onboardingRun'
import { modeSuggestionQueryOptions } from '../../queries/modeSuggestion'

/** A home server mostly runs ready made apps; every other machine starts from the user's own code. */
export function useRecommendedIntent(root: boolean): OnboardingIntent {
  const { data } = useQuery(modeSuggestionQueryOptions(root))
  return data?.mode === 'home' ? 'ready' : 'code'
}

// ref: be7695121fac
