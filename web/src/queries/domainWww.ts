// Apex and www DNS plan and apply (internal/api/dns_www_plan.go, dns_www_apply.go).
import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { domainCutoverKeys } from './domainCutover'

export type WwwMode = 'both' | 'apex_only' | 'www_only'
export type WwwCanonical = 'apex' | 'www'

export interface WwwChoice {
  mode: WwwMode
  canonical: WwwCanonical
}

export interface WwwExistingRecord {
  name: string
  type: string
  value: string
  ttl_seconds: number
}

export interface WwwPlanRecord {
  name: string
  type: string
  value: string
  ttl_seconds: number
  outcome: 'created' | 'updated' | 'unchanged' | 'conflict'
  replaces: WwwExistingRecord[]
  // Public lookup result, present when no provider can read the zone.
  current?: string[]
  state?: 'already_correct' | 'missing'
}

export interface WwwRedirect {
  from: string
  to: string
}

export interface WwwPlan {
  domain: string
  provider: string
  zone: string
  mode: WwwMode
  canonical: WwwCanonical
  records: WwwPlanRecord[]
  redirect: WwwRedirect | null
  message: string
  www_attached?: boolean
  www_points_here?: boolean
  apex_points_here?: boolean
  www_redirects?: boolean
}

export interface WwwApplyRecord extends WwwPlanRecord {
  result: string
  message?: string
}

export interface WwwApplyResult {
  domain: string
  applied: boolean
  records: WwwApplyRecord[]
  redirect: WwwRedirect | null
  redirect_applied: boolean
  redirect_message?: string
  message?: string
  www_attached?: boolean
  attached_now?: boolean
}

export const domainWwwKeys = {
  plan: (app: string, domain: string, choice: WwwChoice) =>
    [
      'domains',
      domain,
      'www-plan',
      app,
      choice.mode,
      choice.canonical,
    ] as const,
}

function base(app: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/domains/${encodeURIComponent(domain)}/dns`
}

export function domainWwwPlanQueryOptions(
  app: string,
  domain: string,
  choice: WwwChoice,
) {
  return queryOptions({
    queryKey: domainWwwKeys.plan(app, domain, choice),
    queryFn: async ({ signal }): Promise<WwwPlan> => {
      const qs = new URLSearchParams({
        mode: choice.mode,
        canonical: choice.canonical,
      })
      return apiRequest<WwwPlan>(`${base(app, domain)}/plan?${qs.toString()}`, {
        fallbackMessage: 'www plan failed',
        signal,
      })
    },
    retry: false,
  })
}

export interface WwwApplyInput extends WwwChoice {
  replace: boolean
  // Only sent as false for "serve both"; omitted keeps the server default.
  redirect?: boolean
  // Adds the www host to the app first; server default is off.
  attach?: boolean
}

export function useApplyDomainWww(app: string, domain: string) {
  const queryClient = useQueryClient()
  return useMutation<WwwApplyResult, ApiError, WwwApplyInput>({
    mutationFn: async (input) => {
      return apiRequest<WwwApplyResult>(`${base(app, domain)}/apply`, {
        method: 'POST',
        body: { ...input, confirm: true },
        fallbackMessage: 'www apply failed',
      })
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: ['domains', domain, 'www-plan'],
      })
      void queryClient.invalidateQueries({
        queryKey: domainCutoverKeys.one(domain),
      })
    },
  })
}
