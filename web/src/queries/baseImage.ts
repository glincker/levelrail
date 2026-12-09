// Hooks for the base image routes. Non-suspense: a control plane without the
// feature (501) must never block the page the card sits on.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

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

const key = (appName: string) =>
  [...appKeys.detail(appName), 'base-image'] as const

async function call<T>(appName: string, suffix: string, method: string) {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/base-image${suffix}`,
    { method },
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
    queryFn: () => call<BaseImageStatus>(appName, '', 'GET'),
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

// ref: aee8fbbe79d9
