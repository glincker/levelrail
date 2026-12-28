import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's logPatternsResource.
export interface NewLogPattern {
  id: string
  template: string
  sample: string
  level: string
  count: number
}

export interface NewLogPatterns {
  deployed_at?: string
  patterns: NewLogPattern[]
  muted: number
}

const path = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/log-patterns`

export function useNewLogPatterns(app: string) {
  return useQuery({
    queryKey: ['log-patterns', app],
    queryFn: ({ signal }) =>
      apiRequest<NewLogPatterns>(path(app), {
        signal,
        fallbackMessage: 'fetch new error patterns failed',
      }),
    retry: false,
  })
}

export function useMuteLogPattern(app: string) {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<void>(`${path(app)}/${encodeURIComponent(id)}/mute`, {
        method: 'PUT',
        fallbackMessage: 'mute pattern failed',
      }),
    invalidate: [['log-patterns', app]],
  })
}

// ref: c70419c51387
