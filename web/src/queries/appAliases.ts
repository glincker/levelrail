// GET/PUT /api/v1/apps/{name}/aliases (internal/api/apps_aliases.go); PUT replaces the whole list.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface AppAliases {
  aliases: string[]
}

export const appAliasKeys = {
  detail: (appName: string) => ['apps', appName, 'aliases'] as const,
}

export function useAppAliases(appName: string) {
  return useQuery({
    queryKey: appAliasKeys.detail(appName),
    queryFn: ({ signal }) =>
      apiRequest<AppAliases>(
        `/api/v1/apps/${encodeURIComponent(appName)}/aliases`,
        { signal, fallbackMessage: 'load app aliases failed' },
      ),
  })
}

export function useSetAppAliases(appName: string) {
  return useApiMutation<AppAliases, string[]>({
    meta: { errorToast: false },
    invalidate: [appAliasKeys.detail(appName)],
    fn: (aliases) =>
      apiRequest<AppAliases>(
        `/api/v1/apps/${encodeURIComponent(appName)}/aliases`,
        {
          method: 'PUT',
          body: { aliases },
          fallbackMessage: 'save app aliases failed',
        },
      ),
  })
}

// ref: 0abdf9fe0b01
