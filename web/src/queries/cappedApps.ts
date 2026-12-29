// Apps a spend cap has stopped (internal/api/spend_cap_pause.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { appKeys } from './apps'
import { spendCapsQueryOptions } from './spendCap'
import { readSignal } from '../lib/apiRequest'

export interface CappedApp {
  app: string
  since: string
}

const cappedKey = ['costs', 'capped-apps'] as const

async function send(url: string, what: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return res
}

export function useCappedApps() {
  return useQuery({
    queryKey: cappedKey,
    queryFn: async ({ signal }): Promise<CappedApp[]> => {
      const res = await send(
        '/api/v1/costs/capped-apps',
        'Loading capped apps',
        { signal: readSignal(signal) },
      )
      const body: unknown = await res.json()
      return Array.isArray(body) ? (body as CappedApp[]) : []
    },
  })
}

export function useResumeCappedApp(app: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    invalidate: [cappedKey, spendCapsQueryOptions().queryKey, appKeys.all],
    invalidateOnError: [cappedKey],
    fn: async (reason) => {
      await send(
        `/api/v1/apps/${encodeURIComponent(app)}/budget/resume`,
        'Resuming the app',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ reason }),
        },
      )
    },
  })
}

// ref: b0a227447f52
