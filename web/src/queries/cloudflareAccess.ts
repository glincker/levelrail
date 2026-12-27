// Matches /api/v1/cloudflare/access. Every wire shape of the Access tab lives here.

import { useQuery } from '@tanstack/react-query'
import { asList } from '../lib/utils'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export type AccessSource =
  'ok' | 'unavailable' | 'forbidden' | 'not_connected' | 'not_set_up'
export type AccessDecision = 'allow' | 'deny' | 'bypass' | 'non_identity'
export type AccessType = 'self_hosted' | 'saas' | 'ssh' | 'vnc' | 'other'

export interface AccessInclude {
  emails: string[]
  email_domains: string[]
  idp_ids: string[]
  everyone: boolean
}

export interface AccessPolicy {
  id: string
  name: string
  decision: AccessDecision
  include: AccessInclude
}

export interface AccessApp {
  id: string
  name: string
  domain: string
  // Extra hostnames of a self-hosted app; older servers omit the field.
  self_hosted_domains?: string[]
  type: AccessType
  session_duration: string
  levelrail_managed: boolean
  policies: AccessPolicy[]
  app: { name: string; domain: string } | null
}

export interface AccessIdp {
  id: string
  name: string
  type: string
}

export interface AccessList {
  team_domain?: string | null
  apps: AccessApp[]
  idps: AccessIdp[]
  sources: { cloudflare: AccessSource }
}

export interface AccessRule {
  emails: string[]
  email_domains: string[]
  idp_ids: string[]
}

export interface AccessChange {
  field: string
  from: unknown
  to: unknown
}

// Each dry run fills only the part that matches its operation.
export interface AccessPlanBody {
  create?: {
    domain: string
    name?: string
    session_duration?: string
    rule: AccessRule
  }
  changes?: AccessChange[]
  widens?: boolean
  delete?: { id: string; domain: string }
  exposes?: { domain: string; public: boolean }
}

export interface AccessPlan {
  plan: AccessPlanBody
  critical?: boolean
  step_up?: StepUpNeed
}

export interface CreateAccessInput {
  domain: string
  name?: string
  session_duration?: string
  rule: AccessRule
  dry_run: boolean
}

export interface PatchAccessInput {
  id: string
  name?: string
  session_duration?: string
  rule?: AccessRule
  force?: boolean
  dry_run: boolean
}

export const accessKey = ['cloudflare', 'access'] as const
const BASE = '/api/v1/cloudflare/access/apps'
const one = (id: string) => `${BASE}/${encodeURIComponent(id)}`

export const ACCESS_WRITE = 'cloudflare.access.write'
export const ACCESS_SCOPE = 'account/area:access'

export const isAccessUnavailable = isCfUnavailable
export const isAccessNoGrant = (e: unknown) => hasCode(e, 'missing_grant')
export const isInvalidAccessRule = (e: unknown) =>
  hasCode(e, 'invalid_access_rule')
export const isAccessAppExists = (e: unknown) => hasCode(e, 'access_app_exists')
export const isAccessNotSetUp = (e: unknown) => hasCode(e, 'access_not_set_up')
export const isAccessUnmanaged = (e: unknown) =>
  hasCode(e, 'access_app_unmanaged')

// idps is null when the account has no identity provider.
function toAccessList(l: AccessList): AccessList {
  return { ...l, apps: asList(l.apps), idps: asList(l.idps) }
}

export function useAccessApps() {
  return useQuery({
    ...cfCache('slow'),
    queryKey: accessKey,
    queryFn: async ({ signal }): Promise<AccessList> =>
      toAccessList(
        await cfRequest<AccessList>(BASE, {
          signal,
          fallbackMessage: 'Could not load Access applications',
        }),
      ),
    retry: false,
  })
}

export function useCreateAccessApp() {
  return useApiMutation<AccessPlan | { app: AccessApp }, CreateAccessInput>({
    meta: { errorToast: false },
    fn: (body) =>
      cfRequest(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not create the Access application',
      }),
    invalidate: (v) => (v.dry_run ? [] : [[...accessKey]]),
  })
}

export function usePatchAccessApp() {
  return useApiMutation<AccessPlan | { app: AccessApp }, PatchAccessInput>({
    meta: { errorToast: false },
    fn: ({ id, ...body }) =>
      cfRequest(one(id), {
        method: 'PATCH',
        body,
        fallbackMessage: 'Could not change the Access application',
      }),
    invalidate: (v) => (v.dry_run ? [] : [[...accessKey]]),
  })
}

export function previewDeleteAccessApp(
  id: string,
  force: boolean,
): Promise<AccessPlan> {
  return cfRequest<AccessPlan>(
    `${one(id)}?dry_run=true${force ? '&force=true' : ''}`,
    { method: 'DELETE', fallbackMessage: 'Could not preview the removal' },
  )
}

export function useDeleteAccessApp() {
  return useApiMutation<unknown, { id: string; force: boolean }>({
    meta: { errorToast: false },
    fn: ({ id, force }) =>
      cfRequest(`${one(id)}${force ? '?force=true' : ''}`, {
        method: 'DELETE',
        fallbackMessage: 'Could not remove the Access application',
      }),
    invalidate: [[...accessKey]],
  })
}

// Primary domain first, then the extra self-hosted ones, without repeats.
export function appDomains(app: AccessApp): string[] {
  return [...new Set([app.domain, ...(app.self_hosted_domains ?? [])])].filter(
    (d) => d !== '',
  )
}

// ref: 22f3efbb3524
