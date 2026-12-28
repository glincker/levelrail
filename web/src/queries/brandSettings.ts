// GET/PUT /api/v1/settings/brand (internal/api/brand.go).

import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { brandKeys } from './brand'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export interface BrandFields {
  name: string
  primary_color: string
  primary_color_dark: string
  logo_svg: string
  support_url: string
  support_email: string
  docs_url: string
  discussions_url: string
}

export interface BrandSettings {
  overrides: BrandFields
  base: BrandFields
  effective: BrandFields
}

export const brandSettingsKey = ['brand-settings'] as const

const ENDPOINT = '/api/v1/settings/brand'

async function send(
  method: 'GET' | 'PUT',
  body?: BrandFields,
  signal?: AbortSignal,
): Promise<BrandSettings> {
  const res = await fetch(ENDPOINT, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `brand settings request failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as BrandSettings
}

export function brandSettingsQueryOptions() {
  return queryOptions({
    queryKey: brandSettingsKey,
    queryFn: ({ signal }) => send('GET', undefined, signal),
    staleTime: 60_000,
  })
}

export function useBrandSettings() {
  return useQuery(brandSettingsQueryOptions())
}

export function useUpdateBrandSettings() {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    fn: (b: BrandFields) => send('PUT', b),
    // The public brand query never goes stale on its own, so refresh it after an edit.
    invalidate: [brandKeys.all],
    onSuccess: (saved) => {
      queryClient.setQueryData(brandSettingsKey, saved)
    },
  })
}
