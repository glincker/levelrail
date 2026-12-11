// Network shares attached to one app (internal/api/app_shares.go): list,
// full-replace, and an on-demand mount check on the app's node.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface AppShareMount {
  name: string
  share: string
  share_id: string
  container_path: string
  subpath?: string
  read_only: boolean
  status: 'pending' | 'ready' | 'error'
  error?: string
  checked_at?: string
}

export interface AppShareInput {
  name: string
  share: string
  container_path: string
  subpath?: string
  read_only?: boolean
}

interface AppSharesResponse {
  name: string
  mounts: AppShareMount[]
}

const appShareKey = (appName: string) => ['app-shares', appName] as const

function appSharesPath(appName: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/shares`
}

export function useAppShares(appName: string) {
  return useQuery({
    queryKey: appShareKey(appName),
    queryFn: ({ signal }) =>
      apiRequest<AppSharesResponse>(appSharesPath(appName), {
        signal,
        fallbackMessage: 'fetch app network shares failed',
      }),
  })
}

export function useSetAppShares(appName: string) {
  return useApiMutation<
    AppSharesResponse,
    { mounts: AppShareInput[]; force?: boolean }
  >({
    fn: (body) =>
      apiRequest<AppSharesResponse>(appSharesPath(appName), {
        method: 'PUT',
        body,
        fallbackMessage: 'set app network shares failed',
      }),
    invalidate: [appShareKey(appName)],
  })
}

export function useCheckAppShares(appName: string) {
  return useApiMutation<AppSharesResponse>({
    fn: () =>
      apiRequest<AppSharesResponse>(`${appSharesPath(appName)}/check`, {
        method: 'POST',
        fallbackMessage: 'check app network shares failed',
      }),
    invalidate: [appShareKey(appName)],
  })
}
// ref: b84e3478950f
