// One attempt per call at a new install's login page (internal/api/app_first_answer.go).
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'

export interface FirstAnswer {
  service: string
  path: string
  status: 'answered' | 'not_answering' | 'not_checked'
  checked_at: string
  took_ms?: number
  code?: number
  attempts: number
  detail?: string
}

export function useFirstAnswer(name: string, since: string, stopped: boolean) {
  return useQuery({
    queryKey: ['first-answer', name, since] as const,
    queryFn: ({ signal }) =>
      apiRequest<FirstAnswer>(
        `/api/v1/apps/${encodeURIComponent(name)}/first-answer?since=${encodeURIComponent(since)}`,
        { fallbackMessage: 'check first answer failed', signal },
      ),
    retry: false,
    enabled: !stopped,
    refetchInterval: (query) =>
      query.state.data?.status === 'answered' ? false : pollMs('live'),
  })
}

// ref: b603b753fdff
