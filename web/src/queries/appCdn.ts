// Per-app Cloudflare proxy override: internal/api/app_cdn.go.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface AppCdn {
  app: string
  /** null means the app follows the server-wide setting. */
  proxied: boolean | null
  global_proxied: boolean
  effective: boolean
}

const url = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/cdn`
const key = (app: string) => ['apps', app, 'cdn'] as const

export function useAppCdn(app: string) {
  return useQuery<AppCdn, ApiError>({
    queryKey: key(app),
    enabled: app.length > 0,
    staleTime: 15_000,
    queryFn: async ({ signal }) => {
      return apiRequest<AppCdn>(url(app), {
        fallbackMessage: 'load CDN setting failed',
        signal,
      })
    },
  })
}

export interface AppCdnResync {
  dry_run: boolean
  updated: number
  failed: number
  records: {
    domain: string
    name: string
    type: string
    result: 'updated' | 'would_update' | 'unchanged' | 'skipped' | 'error'
    message?: string
  }[]
}

export function useResyncAppCdn(app: string) {
  return useMutation<AppCdnResync, ApiError, boolean>({
    mutationFn: async (dryRun) => {
      return apiRequest<AppCdnResync>(`${url(app)}/resync`, {
        method: 'POST',
        body: { dry_run: dryRun },
        fallbackMessage: 'check DNS records failed',
      })
    },
  })
}

export function useSetAppCdn(app: string) {
  const queryClient = useQueryClient()
  return useMutation<AppCdn, ApiError, boolean | null>({
    mutationFn: async (proxied) => {
      return apiRequest<AppCdn>(url(app), {
        method: 'PUT',
        body: { proxied },
        fallbackMessage: 'save CDN setting failed',
      })
    },
    onSuccess: (data) => {
      queryClient.setQueryData(key(app), data)
    },
  })
}
