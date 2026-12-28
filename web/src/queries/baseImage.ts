// Hooks for the base image routes. Non-suspense: a control plane without the
// feature (501) must never block the page the card sits on.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export type VulnTotals = {
  critical: number
  high: number
  medium: number
  low: number
  unknown: number
}

export type BaseImage = {
  ref: string
  built_digest: string
  latest_digest?: string
  updated: boolean
  security_fix: boolean
  checked_at?: string
  error?: string
  current_findings?: VulnTotals
  new_findings?: VulnTotals
}

export type BaseImageStatus = {
  check_enabled: boolean
  recorded: boolean
  images: BaseImage[]
  update_available: boolean
  security_fix: boolean
  rebuild: { available: boolean; reason?: string }
}

export type BaseImageAutoRebuild = {
  enabled: boolean
  window_cron?: string
  window_minutes?: number
  blocked?: string
  blocked_message?: string
  next_allowed_at?: string
  health_minutes: number
  last_run?: {
    status: string
    reason?: string
    message?: string
    rollback_deploy_id?: string
    started_at: string
  }
}

export type SetBaseImageAutoRebuild = {
  enabled?: boolean
  window_cron?: string
  window_minutes?: number
}

const key = (appName: string) =>
  [...appKeys.detail(appName), 'base-image'] as const

const autoKey = (appName: string) => [...key(appName), 'auto'] as const

async function call<T>(
  appName: string,
  suffix: string,
  method: string,
  body?: SetBaseImageAutoRebuild,
  signal?: AbortSignal,
) {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/base-image${suffix}`,
    body
      ? {
          method,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
          signal: methodSignal(method, signal),
        }
      : { method, signal: methodSignal(method, signal) },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `base image request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useBaseImage(appName: string) {
  return useQuery({
    queryKey: key(appName),
    queryFn: ({ signal }) =>
      call<BaseImageStatus>(appName, '', 'GET', undefined, signal),
    retry: false,
  })
}

export function useCheckBaseImage(appName: string) {
  const queryClient = useQueryClient()
  return useApiMutation<BaseImageStatus>({
    fn: () => call<BaseImageStatus>(appName, '/check', 'POST'),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.setQueryData(key(appName), data)
    },
  })
}

export function useRebuildBaseImage(appName: string) {
  return useApiMutation<{ deploy_id: string }>({
    fn: () => call<{ deploy_id: string }>(appName, '/rebuild', 'POST'),
    invalidate: [appKeys.detail(appName)],
  })
}

export function useBaseImageAutoRebuild(appName: string) {
  return useQuery({
    queryKey: autoKey(appName),
    queryFn: ({ signal }) =>
      call<BaseImageAutoRebuild>(
        appName,
        '/auto-rebuild',
        'GET',
        undefined,
        signal,
      ),
    retry: false,
  })
}

export function useSetBaseImageAutoRebuild(appName: string) {
  const queryClient = useQueryClient()
  return useApiMutation<BaseImageAutoRebuild, SetBaseImageAutoRebuild>({
    fn: (change) =>
      call<BaseImageAutoRebuild>(appName, '/auto-rebuild', 'PUT', change),
    // The update window is shared with image auto-update, shown under the same app key.
    invalidate: [appKeys.detail(appName)],
    onSuccess: (data) => {
      queryClient.setQueryData(autoKey(appName), data)
    },
  })
}

// ref: aee8fbbe79d9
