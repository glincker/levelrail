// GET/PUT /api/v1/apps/{name}/auto-update and POST .../auto-update/check
// (internal/api/image_auto_update.go): redeploy when the image tag moves.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { updateCenterKey } from './updateCenter'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface ImageAutoUpdate {
  enabled: boolean
  last_checked_at?: string
  last_result?: string
  has_webhook: boolean
  has_signing_secret?: boolean
  window_cron?: string
  window_minutes?: number
  version_range?: string
}

/** Omitted window fields stay unchanged on the server; an empty cron clears the window. */
export interface ImageAutoUpdateInput {
  enabled: boolean
  window_cron?: string
  window_minutes?: number
  /** Omitted leaves the range unchanged; an empty string clears it. */
  version_range?: string
}

export interface ImageUpdateWebhook {
  path: string
  token: string
  /** Shown once; the GitHub package webhook secret. */
  signing_secret?: string
}

export const imageAutoUpdateKeys = {
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'auto-update'] as const,
}

function url(appName: string, suffix = '') {
  return `/api/v1/apps/${encodeURIComponent(appName)}/auto-update${suffix}`
}

export function imageAutoUpdateQueryOptions(appName: string) {
  return queryOptions({
    queryKey: imageAutoUpdateKeys.detail(appName),
    queryFn: ({ signal }) =>
      apiRequest<ImageAutoUpdate>(url(appName, ''), {
        signal,
        fallbackMessage: 'fetch image auto-update failed',
      }),
  })
}

export function useImageAutoUpdate(appName: string) {
  return useSuspenseQuery(imageAutoUpdateQueryOptions(appName))
}

export function useSetImageAutoUpdate(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<ImageAutoUpdate, ApiError, ImageAutoUpdateInput>({
    mutationFn: (input) =>
      apiRequest<ImageAutoUpdate>(url(appName, ''), {
        method: 'PUT',
        body: input,
        fallbackMessage: 'set image auto-update failed',
      }),
    onSuccess: (result) => {
      queryClient.setQueryData(imageAutoUpdateKeys.detail(appName), result)
    },
  })
}

export function useCheckImageUpdate(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<ImageAutoUpdate, ApiError, { apply: boolean }>({
    // Without apply the server only reports; apply=true is the explicit deploy.
    mutationFn: ({ apply }) =>
      apiRequest<ImageAutoUpdate>(
        url(appName, apply ? '/check?apply=true' : '/check'),
        { method: 'POST', fallbackMessage: 'image update check failed' },
      ),
    onSuccess: (result) => {
      queryClient.setQueryData(imageAutoUpdateKeys.detail(appName), result)
      void queryClient.invalidateQueries({
        queryKey: appKeys.detail(appName),
        exact: true,
      })
      void queryClient.invalidateQueries({ queryKey: updateCenterKey })
    },
  })
}

export function useRotateImageUpdateWebhook(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<ImageUpdateWebhook, ApiError, void>({
    mutationFn: async () => {
      return apiRequest<ImageUpdateWebhook>(url(appName, '/webhook'), {
        method: 'POST',
        fallbackMessage: 'create webhook failed',
      })
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: imageAutoUpdateKeys.detail(appName),
      })
    },
  })
}
