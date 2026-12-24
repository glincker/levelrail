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
import { ApiError, readErrorMessage } from '../lib/apiError'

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

async function request(
  appName: string,
  init: RequestInit | undefined,
  suffix: string,
  failure: string,
): Promise<ImageAutoUpdate> {
  const res = await fetch(url(appName, suffix), init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${failure}: ${res.status}`),
    )
  }
  return (await res.json()) as ImageAutoUpdate
}

export function imageAutoUpdateQueryOptions(appName: string) {
  return queryOptions({
    queryKey: imageAutoUpdateKeys.detail(appName),
    queryFn: () =>
      request(appName, undefined, '', 'fetch image auto-update failed'),
  })
}

export function useImageAutoUpdate(appName: string) {
  return useSuspenseQuery(imageAutoUpdateQueryOptions(appName))
}

export function useSetImageAutoUpdate(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<ImageAutoUpdate, ApiError, ImageAutoUpdateInput>({
    mutationFn: (input) =>
      request(
        appName,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        '',
        'set image auto-update failed',
      ),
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
      request(
        appName,
        { method: 'POST' },
        apply ? '/check?apply=true' : '/check',
        'image update check failed',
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
      const res = await fetch(url(appName, '/webhook'), { method: 'POST' })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `create webhook failed: ${res.status}`),
        )
      }
      return (await res.json()) as ImageUpdateWebhook
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: imageAutoUpdateKeys.detail(appName),
      })
    },
  })
}
