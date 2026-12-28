import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
    queryFn: async (): Promise<DeveloperStartData> => {
      const res = await fetch('/api/v1/me/developer-start')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `developer start failed: ${res.status}`),
        )
      }
      return (await res.json()) as DeveloperStartData
    },
    refetchInterval: pollMs('live'),
  })
}

// ref: 509f362a2bdb
