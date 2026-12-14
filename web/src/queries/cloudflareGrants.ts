import { queryOptions, useQuery } from '@tanstack/react-query'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export type GrantTier = 'read' | 'write' | 'write:sensitive'

export interface GrantAction {
  name: string
  tier: GrantTier
  areas: string[]
}

export interface Grant {
  id: string
  team_id: string
  team_name: string
  scope: string
  actions: string[]
  expires_at: string | null
  created_by: string
  created_at: string
}

export interface GrantsList {
  grants: Grant[]
  actions: GrantAction[]
  never_grantable: string[]
}

export interface GrantInput {
  team_id: string
  scope: string
  actions: string[]
  expires_at?: string
}

export interface GrantPatch {
  actions?: string[]
  expires_at?: string | null
}

export interface GrantPlan {
  plan: { create: Partial<Grant> }
  applied: false
}

export interface GrantsMe {
  root: boolean
  effective: { scope: string; actions: string[] }[]
}

const BASE = '/api/v1/cloudflare/grants'
export const grantsKey = ['cloudflare', 'grants'] as const
export const grantsMeKey = ['cloudflare', 'grants', 'me'] as const

export { isCfUnavailable as isGrantsUnavailable }
export const isNoEscalation = (e: unknown) => hasCode(e, 'no_escalation')
export const isGrantExists = (e: unknown) => hasCode(e, 'grant_exists')

export function useGrants(
  filter: { teamId?: string; scope?: string } = {},
  enabled = true,
) {
  const params = new URLSearchParams()
  if (filter.teamId) params.set('team_id', filter.teamId)
  if (filter.scope) params.set('scope', filter.scope)
  const qs = params.toString()
  return useQuery({
    ...cfCache('slow'),
    queryKey: [...grantsKey, 'list', filter.teamId ?? '', filter.scope ?? ''],
    queryFn: ({ signal }) =>
      cfRequest<GrantsList>(qs ? `${BASE}?${qs}` : BASE, {
        signal,
        fallbackMessage: 'Could not load Cloudflare grants',
      }),
    enabled,
    retry: false,
  })
}

export function grantsMeQueryOptions() {
  return queryOptions({
    ...cfCache('slow'),
    queryKey: grantsMeKey,
    queryFn: ({ signal }) =>
      cfRequest<GrantsMe>(`${BASE}/me`, {
        signal,
        fallbackMessage: 'Could not load your Cloudflare access',
      }),
    retry: false,
  })
}

export function useGrantsMe() {
  return useQuery(grantsMeQueryOptions())
}

// True when scope `held` contains scope `wanted`, widest first.
export function scopeCovers(held: string, wanted: string): boolean {
  return held === 'account' || held === wanted || wanted.startsWith(`${held}/`)
}

// Fail closed while loading or on error; the server stays the real gate.
export function canDo(
  me: GrantsMe | undefined,
  action: string,
  scope?: string,
): boolean {
  if (!me) return false
  if (me.root) return true
  return me.effective.some(
    (e) =>
      e.actions.includes(action) &&
      (scope === undefined || scopeCovers(e.scope, scope)),
  )
}

export function useCloudflareCan(action: string, scope?: string): boolean {
  const me = useGrantsMe()
  return canDo(me.data, action, scope)
}

export function grantDryRun(input: GrantInput) {
  return cfRequest<GrantPlan>(BASE, {
    method: 'POST',
    body: { ...input, dry_run: true },
    fallbackMessage: 'Could not preview the grant',
  })
}

export function useCreateGrant() {
  return useApiMutation<{ grant: Grant }, GrantInput>({
    meta: { errorToast: false },
    fn: (input) =>
      cfRequest<{ grant: Grant }>(BASE, {
        method: 'POST',
        body: { ...input, dry_run: false },
        fallbackMessage: 'Could not create the grant',
      }),
    invalidate: [[...grantsKey]],
  })
}

export function useUpdateGrant() {
  return useApiMutation<{ grant: Grant }, { id: string; patch: GrantPatch }>({
    meta: { errorToast: false },
    fn: ({ id, patch }) =>
      cfRequest<{ grant: Grant }>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        body: patch,
        fallbackMessage: 'Could not update the grant',
      }),
    invalidate: [[...grantsKey]],
  })
}

export function useDeleteGrant() {
  return useApiMutation<null, string>({
    meta: { errorToast: false },
    fn: (id) =>
      cfRequest<null>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'Could not remove the grant',
      }),
    invalidate: [[...grantsKey]],
  })
}

// ref: f8e004e6ebf5
