import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'

export interface SleepSaver {
  name: string
  asleep_seconds_7d: number
  wake_count_7d: number
  // Absent when the saving could not be worked out.
  memory_gib_hours_saved_7d?: number
}

export function useSleepSavers() {
  return useQuery({
    queryKey: ['sleep-savers'] as const,
    queryFn: ({ signal }) =>
      apiRequest<{ top_savers: SleepSaver[] | null }>(
        '/api/v1/sleep/overview',
        { fallbackMessage: 'fetch sleep savers failed', signal },
      ),
    refetchInterval: pollMs('steady'),
  })
}

// ref: bd51d061b139
