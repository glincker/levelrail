import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

export type AppFollow = {
  app: string
  following: boolean
  push_ready: boolean
}

function send<T>(
  url: string,
  method = 'GET',
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, {
    method,
    signal,
    fallbackMessage: 'follow request failed',
  })
}

const followUrl = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/follow`

export const appFollowQueryOptions = (app: string) =>
  queryOptions({
    queryKey: ['appFollow', app],
    queryFn: ({ signal }) => send<AppFollow>(followUrl(app), undefined, signal),
    retry: false,
  })

export const followedAppsQueryOptions = () =>
  queryOptions({
    queryKey: ['followedApps'],
    queryFn: ({ signal }) =>
      send<{ apps: string[] }>('/api/v1/me/follows', undefined, signal),
    retry: false,
  })

export function useSetAppFollow(app: string) {
  const queryClient = useQueryClient()
  return useApiMutation({
    fn: (follow: boolean) =>
      send<AppFollow>(followUrl(app), follow ? 'PUT' : 'DELETE'),
    invalidate: [followedAppsQueryOptions().queryKey],
    onSuccess: (res) => {
      queryClient.setQueryData(appFollowQueryOptions(app).queryKey, res)
    },
  })
}

// ref: 57d35b20cae3
