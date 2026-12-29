// GET /api/v1/status-reasons (internal/api/status_reasons.go): the plain
// explanation and next step for every deploy status reason.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface StatusReason {
  code: string
  kind: string
  meaning: string
  next_step: string
}

export const statusReasonKeys = {
  all: ['status-reasons'] as const,
}

export async function fetchStatusReasons(
  signal?: AbortSignal,
): Promise<StatusReason[]> {
  return (
    (await apiRequest<StatusReason[] | null>('/api/v1/status-reasons', {
      fallbackMessage: 'fetch status reasons failed',
      signal,
    })) ?? []
  )
}

// The catalog only changes with a release, so it is fetched once per session.
export function statusReasonsQueryOptions() {
  return queryOptions({
    queryKey: statusReasonKeys.all,
    queryFn: ({ signal }) => fetchStatusReasons(signal),
    staleTime: Infinity,
    retry: false,
  })
}

export function useStatusReasons() {
  return useQuery(statusReasonsQueryOptions())
}
