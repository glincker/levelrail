// Query-key factory and fetcher for GET /api/v1/apps/{name}/requests
// (internal/api/requests.go): ingress request rate, error rates and
// latency percentiles for one app.

import { keepPreviousData, queryOptions, useQuery } from '@tanstack/react-query'
import type { RequestSeries } from '../types/requests'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export const requestKeys = {
  series: (
    appName: string,
    fromIso: string,
    toIso: string,
    step: string | undefined,
    maxPoints?: number,
    compare?: boolean,
  ) =>
    [
      ...appKeys.detail(appName),
      'requests',
      fromIso,
      toIso,
      step ?? 'auto',
      maxPoints ?? 0,
      compare ?? false,
    ] as const,
}

export interface RequestRangeParams {
  from: Date
  to: Date
  step?: string
  maxPoints?: number
  compare?: boolean
  // Keeps the previous series on screen while a moving window refetches.
  live?: boolean
}

export async function fetchRequestSeries(
  appName: string,
  range: RequestRangeParams,
  signal?: AbortSignal,
): Promise<RequestSeries> {
  const params = new URLSearchParams({
    from: range.from.toISOString(),
    to: range.to.toISOString(),
  })
  if (range.step) {
    params.set('step', range.step)
  }
  if (range.maxPoints) {
    params.set('max_points', String(range.maxPoints))
  }
  if (range.compare) {
    params.set('compare', 'previous')
  }
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/requests?${params.toString()}`,
    { signal: readSignal(signal) },
  )
  if (res.status === 501) {
    throw new ApiError(501, 'telemetry is not configured on this control plane')
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch requests failed: ${res.status}`),
    )
  }
  return (await res.json()) as RequestSeries
}

export function requestSeriesQueryOptions(
  appName: string,
  range: RequestRangeParams,
) {
  return queryOptions({
    queryKey: requestKeys.series(
      appName,
      range.from.toISOString(),
      range.to.toISOString(),
      range.step,
      range.maxPoints,
      range.compare,
    ),
    queryFn: ({ signal }) => fetchRequestSeries(appName, range, signal),
    placeholderData: range.live ? keepPreviousData : undefined,
  })
}

export function useRequestSeries(appName: string, range: RequestRangeParams) {
  return useQuery(requestSeriesQueryOptions(appName, range))
}
