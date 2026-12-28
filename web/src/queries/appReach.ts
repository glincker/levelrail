// Matches internal/api/app_reach.go, app_reach_plan.go and firewall_protection.go.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { firewallKeys, type FwRule, type FwRuleInput } from './firewallEdge'
import { useApiMutation } from './useApiMutation'

export type Reach =
  'nobody' | 'machine' | 'local' | 'addresses' | 'internet' | 'unknown'
export type ReachPreset = 'public' | 'local' | 'addresses' | 'login'

export interface ReachDomain {
  domain: string
  automatic: boolean
  reach: Reach
  allowed: string[]
  other_allowed?: number
  open_paths: string[]
  custom_rules?: boolean
  sign_in: boolean
  wildcard?: boolean
}

export interface ReachPort {
  port: number
  protocol: string
  kind: 'app' | 'published' | 'stream'
  reach: Reach
  allowed: string[]
  skips_firewall: boolean
  reason?: string
}

export interface ReachRequest {
  preset: ReachPreset
  addresses?: string[]
  open_paths?: string[]
  allow_caller?: boolean
  sign_in?: boolean
}

export interface AppReach {
  app: string
  reach: Reach
  current: {
    preset: ReachPreset
    addresses: string[]
    open_paths: string[]
    sign_in: boolean
  }
  domains: ReachDomain[]
  ports: ReachPort[]
  local_instance: boolean
  behind_nat: boolean
  client_addresses: string
  caller_address?: string
}

export interface ReachStep {
  kind: string
  rule?: FwRuleInput
  rule_id?: string
  rule_name?: string
  sign_in?: { enabled: boolean; allow: string }
}

export interface ReachPlan {
  app: string
  preset: ReachPreset
  blocked?: string
  unchanged: boolean
  after: ReachDomain[]
  allowed: string[]
  caller_address?: string
  caller_added: boolean
  warnings: string[]
  ports: ReachPort[]
  steps: ReachStep[]
  undo: ReachRequest
}

export interface FirewallProtection {
  os: string
  in_container: boolean
  local_instance: boolean
  managed_vm: boolean
  rules_enabled: number
  bot_protection: boolean
  auto_bans: boolean
  attack_mode: boolean
  host_firewall: {
    supported: boolean
    backend?: string
    active: boolean
    managed: boolean
  }
  client_addresses:
    'real' | 'loopback' | 'trusted_proxy' | 'proxy_hidden' | 'docker_hidden'
  open_ports: number
}

const base = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/reach`

// Under the firewall prefix, so any rule change refreshes the card.
export const reachKeys = {
  app: (app: string) => [...firewallKeys.all, 'reach', app] as const,
  plan: (app: string, search: string) =>
    [...firewallKeys.all, 'reach', app, 'plan', search] as const,
  protection: [...firewallKeys.all, 'protection'] as const,
}

export function planSearch(req: ReachRequest): string {
  const q = new URLSearchParams({ preset: req.preset })
  for (const a of req.addresses ?? []) q.append('address', a)
  for (const p of req.open_paths ?? []) q.append('open_path', p)
  if (req.allow_caller !== undefined)
    q.set('allow_caller', String(req.allow_caller))
  if (req.sign_in !== undefined) q.set('sign_in', String(req.sign_in))
  return q.toString()
}

function fetchPlan(
  app: string,
  req: ReachRequest,
  signal?: AbortSignal,
): Promise<ReachPlan> {
  return apiRequest(`${base(app)}/plan?${planSearch(req)}`, {
    fallbackMessage: 'access preview failed',
    signal,
  })
}

export function useAppReach(app: string) {
  return useQuery(
    queryOptions({
      queryKey: reachKeys.app(app),
      queryFn: ({ signal }) =>
        apiRequest<AppReach>(base(app), {
          signal,
          fallbackMessage: 'app access failed',
        }),
      staleTime: 15_000,
    }),
  )
}

export function useReachPlan(app: string, req: ReachRequest | null) {
  return useQuery({
    queryKey: reachKeys.plan(app, req ? planSearch(req) : ''),
    queryFn: ({ signal }) => fetchPlan(app, req as ReachRequest, signal),
    enabled: req !== null,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })
}

export function useFirewallProtection() {
  return useQuery({
    queryKey: reachKeys.protection,
    queryFn: ({ signal }) =>
      apiRequest<FirewallProtection>('/api/v1/firewall/protection', {
        signal,
        fallbackMessage: 'firewall protection failed',
      }),
    staleTime: 60_000,
  })
}

const RULES = '/api/v1/firewall/edge/rules'

function deleteRule(id: string): Promise<null> {
  return apiRequest(`${RULES}/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    fallbackMessage: 'removing a firewall rule failed',
  })
}

/**
 * Makes a plan's calls in order. New rules are taken back when one of them is
 * refused, so a failed step never leaves half a restriction behind.
 */
export async function applyReachSteps(
  app: string,
  steps: ReachStep[],
): Promise<void> {
  const created: string[] = []
  for (const step of steps) {
    if (step.kind === 'create_rule' && step.rule) {
      try {
        const rule = await apiRequest<FwRule>(RULES, {
          method: 'POST',
          body: step.rule,
          fallbackMessage: 'adding a firewall rule failed',
        })
        created.push(rule.id)
      } catch (e) {
        await Promise.allSettled(created.map(deleteRule))
        throw e
      }
    } else if (step.kind === 'delete_rule' && step.rule_id) {
      await deleteRule(step.rule_id)
    } else if (step.kind === 'sign_in' && step.sign_in) {
      await apiRequest(`/api/v1/apps/${encodeURIComponent(app)}/login-gate`, {
        method: 'PUT',
        body: step.sign_in,
        fallbackMessage: 'changing the sign-in failed',
      })
    } else {
      throw new Error(`unknown step ${step.kind}`)
    }
  }
}

const invalidateFor = (app: string) => [
  firewallKeys.all,
  ['apps', app, 'login-gate'],
]

export function useApplyReach(app: string) {
  return useApiMutation({
    fn: (plan: ReachPlan) => applyReachSteps(app, plan.steps),
    invalidate: invalidateFor(app),
  })
}

/** Plans against the present rules first, so an undo never replays stale ids. */
export function useUndoReach(app: string) {
  return useApiMutation({
    fn: async (req: ReachRequest) => {
      const plan = await fetchPlan(app, req)
      if (plan.blocked) throw new Error(plan.blocked)
      await applyReachSteps(app, plan.steps)
    },
    invalidate: invalidateFor(app),
  })
}
