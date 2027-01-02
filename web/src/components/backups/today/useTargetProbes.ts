import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../../lib/apiRequest'

export interface TargetProbe {
  target_id: string
  healthy: boolean
  last_checked_at?: string
}

/** Shares the cache key of TargetHealthBadge, so one request serves both. */
export function useTargetProbes() {
  return useQuery({
    queryKey: ['backup-target-probes'],
    queryFn: ({ signal }) =>
      apiRequest<TargetProbe[]>('/api/v1/backup-targets/probes', {
        fallbackMessage: 'fetch destination checks failed',
        signal,
      }),
    retry: false,
  })
}

// ref: c1d9e5430fd2
