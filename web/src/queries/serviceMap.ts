// Query for GET /api/v1/service-map (internal/api/servicemap.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { fetchInit } from '../lib/fetchPriority'
import { pollMs } from '../lib/pollTier'
import type { ServiceMap, ServiceMapWindow } from '../types/serviceMap'

export async function fetchServiceMap(
  window: ServiceMapWindow,
  init?: RequestInit,
): Promise<ServiceMap> {
  const res = await fetch(`/api/v1/service-map?window=${window}`, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch service map failed: ${res.status}`),
    )
  }
  return (await res.json()) as ServiceMap
}

export function useServiceMap(window: ServiceMapWindow) {
  return useQuery({
    queryKey: ['service-map', window] as const,
    queryFn: (ctx) => fetchServiceMap(window, fetchInit(ctx)),
    refetchInterval: pollMs('idle'),
  })
}

// ref: f441e5eb1e9d
