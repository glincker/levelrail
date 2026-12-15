// Matches /api/v1/cloudflare/registrar/domains (root only, beta; 403, 404 and 501 mean absent).

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { cfRequest } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export interface RegistrarDomain {
  name: string
  zone_id: string | null
  expires_at: string
  auto_renew: boolean
  locked: boolean
  privacy: boolean
  status: string
}

export interface RegistrarPatch {
  auto_renew?: boolean
  locked?: boolean
}

export interface RegistrarPlan {
  critical?: boolean
  step_up?: StepUpNeed
}

export const registrarKey = ['cloudflare', 'registrar'] as const
const BASE = '/api/v1/cloudflare/registrar/domains'

// Not a failure: the feature is absent, not configured or not allowed for this user.
export const isRegistrarQuiet = (e: unknown) =>
  e instanceof ApiError && [403, 404, 501].includes(e.status)

export function useRegistrarDomains() {
  return useQuery({
    ...cfCache('slow'),
    queryKey: registrarKey,
    queryFn: ({ signal }) =>
      cfRequest<{ domains: RegistrarDomain[] }>(BASE, {
        signal,
        fallbackMessage: 'Could not load the domains',
      }),
    retry: false,
  })
}

export function previewRegistrar(
  name: string,
  patch: RegistrarPatch,
): Promise<RegistrarPlan | null> {
  return cfRequest<RegistrarPlan | null>(
    `${BASE}/${encodeURIComponent(name)}`,
    {
      method: 'PUT',
      body: { ...patch, dry_run: true },
      fallbackMessage: 'Could not preview the change',
    },
  )
}

export function useRegistrarUpdate() {
  return useApiMutation<
    RegistrarPlan | null,
    { name: string; patch: RegistrarPatch }
  >({
    meta: { errorToast: false },
    fn: ({ name, patch }) =>
      cfRequest(`${BASE}/${encodeURIComponent(name)}`, {
        method: 'PUT',
        body: { ...patch, dry_run: false },
        fallbackMessage: 'Could not change the domain',
      }),
    invalidate: [[...registrarKey]],
  })
}

// ref: 75b005684c24
