import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { isRepairPending } from '../lib/repair'
import type { RepairApproval, RepairSession } from '../types/repair'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const REPAIR_POLL_MS = 5000

export const repairKeys = {
  list: (appName: string) => [...appKeys.detail(appName), 'repairs'] as const,
}

function repairUrl(appName: string, suffix = ''): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/repairs${suffix}`
}

async function request<T>(
  url: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(
    url,
    body === undefined
      ? { signal: readSignal(signal) }
      : {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `repair request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useRepairs(appName: string) {
  return useQuery({
    queryKey: repairKeys.list(appName),
    queryFn: ({ signal }) =>
      request<{ sessions: RepairSession[] }>(
        repairUrl(appName),
        undefined,
        signal,
      ),
    select: (data) => data.sessions,
    refetchInterval: (query) =>
      query.state.data?.sessions.some((s) => isRepairPending(s.status))
        ? REPAIR_POLL_MS
        : false,
  })
}

export function useRepairActions(appName: string) {
  const queryClient = useQueryClient()
  const invalidate = [appKeys.detail(appName)]
  // A refused approval can still have moved the session on.
  const onError = () => {
    void queryClient.invalidateQueries({ queryKey: appKeys.detail(appName) })
  }
  const open = useApiMutation({
    fn: (deployId: string) =>
      request<RepairSession>(repairUrl(appName), { deploy_id: deployId }),
    invalidate,
    onError,
  })
  const approve = useApiMutation({
    fn: ({ id, approval }: { id: string; approval: RepairApproval }) =>
      request<RepairSession>(
        repairUrl(appName, `/${encodeURIComponent(id)}/approve`),
        approval,
      ),
    invalidate,
    onError,
  })
  const close = useApiMutation({
    fn: (id: string) =>
      request<RepairSession>(
        repairUrl(appName, `/${encodeURIComponent(id)}/close`),
        {},
      ),
    invalidate,
    onError,
  })
  return { open, approve, close }
}

// ref: 74ac486facdc
