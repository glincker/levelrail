import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
  return useMutation({
    mutationFn: (follow: boolean) =>
      send<AppFollow>(followUrl(app), follow ? 'PUT' : 'DELETE'),
    onSuccess: (res) => {
      queryClient.setQueryData(appFollowQueryOptions(app).queryKey, res)
      void queryClient.invalidateQueries({
        queryKey: followedAppsQueryOptions().queryKey,
      })
    },
  })
}
