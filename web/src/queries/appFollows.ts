import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export type AppFollow = {
  app: string
  following: boolean
  push_ready: boolean
}

async function send<T>(url: string, method = 'GET') {
  const res = await fetch(url, { method })
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  }
  return (await res.json()) as T
}

const followUrl = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/follow`

export const appFollowQueryOptions = (app: string) =>
  queryOptions({
    queryKey: ['appFollow', app],
    queryFn: () => send<AppFollow>(followUrl(app)),
    retry: false,
  })

export const followedAppsQueryOptions = () =>
  queryOptions({
    queryKey: ['followedApps'],
    queryFn: () => send<{ apps: string[] }>('/api/v1/me/follows'),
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
