import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

// Mirrors internal/api/attention_log_drain.go's logDrainDelivery.
export interface LogDrainDelivery {
  state: 'no_data' | 'ok' | 'failing'
  last_success_at?: string
  last_error_at?: string
  last_error?: string
  failures?: number
  dropped_lines?: number
  fix?: string
}

export async function fetchLogDrainDelivery(
  appName: string,
  signal?: AbortSignal,
): Promise<LogDrainDelivery | null> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/log-drain`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch log drain failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as { delivery?: LogDrainDelivery }
  return body.delivery ?? null
}

export function useLogDrainDelivery(appName: string, enabled: boolean) {
  return useQuery({
    queryKey: ['apps', appName, 'log-drain-delivery'] as const,
    queryFn: ({ signal }) => fetchLogDrainDelivery(appName, signal),
    enabled,
    retry: false,
  })
}

// ref: 1901930c1ace
