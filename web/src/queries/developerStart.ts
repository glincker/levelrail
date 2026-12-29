import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'

export interface DeveloperStartData {
  steps: {
    id: 'cli' | 'apps' | 'preview' | 'agent'
    done: boolean
    command?: string
  }[]
  apps: { name: string; url?: string }[]
  apps_total: number
  next_step?: string
}

export function developerStartQueryOptions() {
  return queryOptions({
    queryKey: ['me', 'developer-start'] as const,
    queryFn: async ({ signal }): Promise<DeveloperStartData> => {
      return apiRequest<DeveloperStartData>('/api/v1/me/developer-start', {
        fallbackMessage: 'developer start failed',
        signal,
      })
    },
    refetchInterval: pollMs('live'),
  })
}

// ref: 509f362a2bdb
