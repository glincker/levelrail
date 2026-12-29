// Query-key factory and fetchers for /api/v1/apps/{name}/streams,
// mirroring queries/firewallRules.ts's own shared-queryOptions pattern,
// scoped per app name since a stream always belongs to exactly one app.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import type { AppStream, CreateAppStreamRequest } from '../types/appStream'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export const appStreamKeys = {
  all: ['app-streams'] as const,
  list: (name: string) => [...appStreamKeys.all, name] as const,
}

export async function fetchAppStreams(
  name: string,
  signal?: AbortSignal,
): Promise<AppStream[]> {
  return (
    (await apiRequest<AppStream[] | null>(
      `/api/v1/apps/${encodeURIComponent(name)}/streams`,
      { fallbackMessage: 'fetch app streams failed', signal },
    )) ?? []
  )
}

export function appStreamListQueryOptions(name: string) {
  return queryOptions({
    queryKey: appStreamKeys.list(name),
    queryFn: ({ signal }) => fetchAppStreams(name, signal),
  })
}

export function useAppStreams(name: string) {
  return useSuspenseQuery(appStreamListQueryOptions(name))
}

export async function createAppStream(
  name: string,
  req: CreateAppStreamRequest,
): Promise<AppStream> {
  return apiRequest<AppStream>(
    `/api/v1/apps/${encodeURIComponent(name)}/streams`,
    { method: 'POST', body: req, fallbackMessage: 'create app stream failed' },
  )
}

export function useCreateAppStream(name: string) {
  const queryClient = useQueryClient()
  return useMutation<AppStream, ApiError, CreateAppStreamRequest>({
    mutationFn: (req) => createAppStream(name, req),
    // Also after an error: a failed restart answers 500 with the change already stored.
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: appStreamKeys.list(name) })
    },
  })
}

export async function deleteAppStream(name: string, id: string): Promise<void> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/streams/${encodeURIComponent(id)}`,
    { method: 'DELETE' },
  )
  if (res.status === 204) {
    return
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `delete app stream failed: ${res.status}`),
  )
}

export function useDeleteAppStream(name: string) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: (id) => deleteAppStream(name, id),
    // Also after an error: a failed restart answers 500 with the change already stored.
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: appStreamKeys.list(name) })
    },
  })
}
