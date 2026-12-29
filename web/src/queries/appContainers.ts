// GET /api/v1/apps/{name}/containers: per-replica details, polled for live stats.
import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import type { AppContainer } from '../types/appContainers'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

const POLL_MS = Number(import.meta.env.VITE_APP_CONTAINERS_POLL_MS) || 15_000

export const appContainersKeys = {
  list: (name: string) => [...appKeys.detail(name), 'containers'] as const,
}

export async function fetchAppContainers(
  name: string,
  signal?: AbortSignal,
): Promise<AppContainer[]> {
  return (
    (await apiRequest<AppContainer[] | null>(
      `/api/v1/apps/${encodeURIComponent(name)}/containers`,
      { fallbackMessage: 'fetch app containers failed', signal },
    )) ?? []
  )
}

export function appContainersQueryOptions(name: string) {
  return queryOptions({
    queryKey: appContainersKeys.list(name),
    queryFn: ({ signal }) => fetchAppContainers(name, signal),
    // Background polling stops while the browser tab is hidden.
    refetchInterval: POLL_MS,
    refetchIntervalInBackground: false,
    retry: false,
  })
}

// Replica containers end in -rN; the first one has no suffix.
export function replicaIndexOf(containerName: string): number {
  return Number(/-r(\d+)$/.exec(containerName)?.[1] ?? 0)
}

export function useRestartAppContainer(name: string) {
  const queryClient = useQueryClient()
  // Not awaited, so the button frees up before the list has refetched.
  const refresh = () => {
    void queryClient.invalidateQueries({
      queryKey: appContainersKeys.list(name),
    })
  }
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<{ id: string; name: string }>(
        `/api/v1/apps/${encodeURIComponent(name)}/containers/${encodeURIComponent(id)}/restart`,
        { method: 'POST', fallbackMessage: 'restart instance failed' },
      ),
    invalidate: [],
    onSuccess: refresh,
    onError: refresh,
  })
}

export function useAppContainers(name: string) {
  return useQuery(appContainersQueryOptions(name))
}
