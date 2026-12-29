import { useQuery, useQueryClient } from '@tanstack/react-query'
import type {
  AppContainerChanges,
  LockdownRequest,
  LockdownResult,
} from '../types/containerChanges'
import { apiRequest } from '../lib/apiRequest'
import { appKeys, invalidateOneApp } from './apps'
import { useApiMutation } from './useApiMutation'

export async function fetchContainerChanges(
  name: string,
  signal?: AbortSignal,
): Promise<AppContainerChanges> {
  return apiRequest<AppContainerChanges>(
    `/api/v1/apps/${encodeURIComponent(name)}/container-changes`,
    { fallbackMessage: 'fetch container changes', signal },
  )
}

export function useApplyLockdown(name: string) {
  const queryClient = useQueryClient()
  // The app spec changed; a later save from a cached detail would undo it.
  const refresh = () => invalidateOneApp(queryClient, name)
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: LockdownRequest) =>
      apiRequest<LockdownResult>(
        `/api/v1/apps/${encodeURIComponent(name)}/lockdown`,
        { method: 'POST', body, fallbackMessage: 'apply lock-down' },
      ),
    invalidate: [],
    onSuccess: refresh,
    onError: () => void refresh(),
  })
}

// Disabled on purpose: the diff is expensive, so only refetch() runs it.
export function useContainerChanges(name: string) {
  return useQuery({
    queryKey: [...appKeys.detail(name), 'container-changes'] as const,
    queryFn: ({ signal }) => fetchContainerChanges(name, signal),
    enabled: false,
    retry: false,
  })
}

// ref: 2b1b3098ec07
