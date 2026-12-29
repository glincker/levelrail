// Certificate Transparency watch of the managed domains.
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface CTWatchFinding {
  domain: string
  serial: string
  issuer?: string
  app?: string
  not_before: string
  not_after: string
}

export interface CTWatchStatus {
  enabled: boolean
  interval: string
  last_run?: string
  last_error?: string
  checked: number
  findings: CTWatchFinding[]
}

export const ctWatchKeys = {
  all: ['ct-watch'] as const,
}

async function json(res: Response, what: string): Promise<CTWatchStatus> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as CTWatchStatus
}

export function ctWatchQueryOptions() {
  return queryOptions({
    queryKey: ctWatchKeys.all,
    queryFn: async ({ signal }) =>
      json(
        await fetch('/api/v1/certificates/ct-watch', {
          signal: readSignal(signal),
        }),
        'fetch ct watch',
      ),
    staleTime: 30_000,
  })
}

export function useRunCTWatch() {
  return useApiMutation<CTWatchStatus>({
    fn: async () =>
      json(
        await fetch('/api/v1/certificates/ct-watch/run', { method: 'POST' }),
        'run ct watch',
      ),
    invalidate: [ctWatchKeys.all],
  })
}

// ref: 650f04288ad9
