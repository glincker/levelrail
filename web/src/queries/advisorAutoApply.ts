// Queries for /api/v1/resource-advisor/apps/{name}/auto-apply.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { advisorKeys, useResourceAdvisorEnabled } from './resourceAdvisor'
import type { AdvisorAutoApply } from '../types/resourceAdvisor'
import { readSignal } from '../lib/apiRequest'

async function autoRequest(
  name: string,
  init: RequestInit,
): Promise<AdvisorAutoApply> {
  const res = await fetch(
    `/api/v1/resource-advisor/apps/${encodeURIComponent(name)}/auto-apply`,
    init,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `automatic apply failed: ${res.status}`),
    )
  }
  return (await res.json()) as AdvisorAutoApply
}

const autoKey = (name: string) => [...advisorKeys.all, 'auto', name] as const

export function useAdvisorAutoApply(name: string) {
  const enabled = useResourceAdvisorEnabled()
  return useQuery({
    queryKey: autoKey(name),
    queryFn: ({ signal }) => autoRequest(name, { signal: readSignal(signal) }),
    enabled,
    staleTime: 30_000,
  })
}

export function useSetAdvisorOptOut(name: string) {
  const client = useQueryClient()
  return useApiMutation({
    fn: (optOut: boolean) =>
      autoRequest(name, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ opt_out: optOut }),
      }),
    invalidate: [autoKey(name)],
    onSuccess: (data) => {
      client.setQueryData(autoKey(name), data)
    },
  })
}

// ref: 415bf6cd950d
