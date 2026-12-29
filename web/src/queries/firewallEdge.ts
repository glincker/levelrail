import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const BASE = '/api/v1/firewall/edge'
const REFRESH_MS = 30_000

export type FwAction = 'allow' | 'deny' | 'challenge' | 'log' | 'rate_limit'
export type FwField =
  | 'path'
  | 'host'
  | 'method'
  | 'header'
  | 'query'
  | 'user_agent'
  | 'ip'
  | 'country'
export type FwOp =
  'equals' | 'starts_with' | 'contains' | 'glob' | 'in_cidr' | 'exists'
export type FwMode = 'off' | 'log' | 'challenge' | 'block'
export type FwRange = '1h' | '6h' | '24h'
export type FwOutcome =
  'allowed' | 'denied' | 'challenged' | 'logged' | 'rate_limited'

export type FwSource = 'apps' | 'platform' | 'other' | 'all'
export type FwClass =
  | 'page'
  | 'api'
  | 'asset'
  | 'bot'
  | 'monitor'
  | 'prefetch'
  | 'ignored'
  | 'other'

/** Whose traffic a view counts: one host, one app with all its domains, or one kind of traffic. */
export interface FwSelection {
  scope?: string
  app?: string
  source?: FwSource
}

export const FW_OUTCOMES: readonly FwOutcome[] = [
  'allowed',
  'denied',
  'challenged',
  'logged',
  'rate_limited',
]

export interface FwCondition {
  field: FwField
  op: FwOp
  name?: string
  value?: string
}

// Matches internal/edgefw.Rule plus the hit counters the list adds.
export interface FwRuleInput {
  name: string
  note?: string
  scope?: string
  enabled: boolean
  conditions: FwCondition[]
  action: FwAction
  rate_count?: number
  rate_window_seconds?: number
  /** Counts what the rule would stop without stopping it. */
  dry_run?: boolean
}

export interface FwRule extends FwRuleInput {
  id: string
  position: number
  created_at?: string
  updated_at?: string
  hits: { total: number; last_hit_at?: string; sparkline: number[] }
}

export interface FwStatus {
  active: boolean
  attack_mode: { active: boolean; until?: string; challenge: boolean }
  rules_total: number
  rules_enabled: number
  bot_mode: FwMode
  ai_bot_mode: FwMode
  bans_enabled: boolean
  bans: number
  geo_active: boolean
  range: FwRange
  totals: Record<FwOutcome, number>
  reasons: { reason: string; count: number }[]
  classes?: Record<FwClass, number>
  attack_suggestion: {
    suggested: boolean
    per_minute: number
    threshold: number
    window_minutes: number
  }
  retention: {
    chart_hours: number
    top_minutes: number
    in_memory_only: boolean
    top_capacity: number
    ban_duration: string
    ban_strikes: number
    ban_window: string
  }
}

export interface FwSeriesPoint {
  time: string
  counts: Record<FwOutcome, number>
}

export interface FwTopRow {
  key: string
  count: number
  sparkline: number[]
}

export type FwTopTable = 'ip' | 'denied_ip' | 'user_agent' | 'path' | 'host'

export interface FwTraffic {
  window_minutes: number
  approximate: boolean
  tables: Record<FwTopTable, FwTopRow[]>
}

export interface FwNumbers {
  requests: number
  blocked: number
  bots: number
  errors: number
  client_errors: number
  classes: Record<FwClass, number>
  cached: number
  origin: number
  cache_hit_rate: number
}

export interface FwDomainRow extends FwNumbers {
  domain: string
  part?: string
  cache_enabled: boolean
}

export interface FwGroup extends FwNumbers {
  app?: string
  cache_enabled: boolean
  domains: FwDomainRow[]
}

export interface FwBreakdown {
  range: FwRange
  from: string
  totals: FwNumbers
  apps: FwGroup[]
  other_domains?: FwGroup
  platform?: FwGroup
  direct?: FwGroup
  unknown?: FwGroup
  overflow?: FwGroup
  dashboard_on_edge: boolean
  limited: boolean
}

export interface FwBan {
  ip: string
  reason: string
  started: string
  ends: string
  hits: number
}

export interface FwSettings {
  bot_mode: FwMode
  ai_bot_mode: FwMode
  ai_bot_agents: string[]
  bans_enabled: boolean
  attack_until?: string
  attack_challenge: boolean
  default_ai_bot_agents: string[]
  max_ai_bot_agents: number
  verified_bots: boolean
  verified_clients: FwVerifiedClient[]
  default_verified_clients: FwVerifiedClient[]
  max_verified_clients: number
  scanner_mode: FwScanMode
  /** Empty means the shipped list is in use. */
  scanner_paths: string[]
  default_scanner_paths: string[]
  max_scanner_paths: number
}

export type FwScanMode = 'off' | 'suggest' | 'block'

/** Matches internal/edgefw.Suspect: a client that behaves like a scanner. */
export interface FwSuspect {
  ip: string
  kind: 'probe_paths' | 'not_found_burst'
  probes: number
  not_found: number
  paths: string[]
  hosts: string[]
  user_agent: string
  first_seen: string
  last_seen: string
}

/** Matches internal/edgefw.VerifiedClient: a user agent plus proof of the address. */
export interface FwVerifiedClient {
  name: string
  user_agent: string
  dns_suffixes?: string[]
  ranges?: string[]
}

/** Matches internal/edgefw.Preview. */
export interface FwPreview {
  scanned: number
  matched: number
  matched_ok: number
  clients: number
  since?: string
  samples: { method: string; host: string; path: string; count: number }[]
  unsupported: FwField[]
}

export interface FwAuditEntry {
  id: string
  actor_name: string
  actor_type: string
  action: string
  created_at: string
  detail?: Record<string, string>
}

export interface FwFieldError {
  field: string
  message: string
}

export class FirewallError extends ApiError {
  readonly code?: string
  readonly fields: FwFieldError[]

  constructor(
    status: number,
    message: string,
    code?: string,
    fields?: FwFieldError[],
  ) {
    super(status, message)
    this.name = 'FirewallError'
    this.code = code
    this.fields = fields ?? []
  }
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    ...init,
    headers: init?.body ? { 'Content-Type': 'application/json' } : undefined,
  })
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as {
      error?: string
      code?: string
      fields?: FwFieldError[]
    } | null
    throw new FirewallError(
      res.status,
      body?.error ?? `firewall request failed: ${res.status}`,
      body?.code,
      body?.fields,
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

function query({ scope, app, source }: FwSelection, range?: FwRange): string {
  const q = new URLSearchParams()
  if (scope) q.set('scope', scope)
  if (app) q.set('app', app)
  if (source) q.set('source', source)
  if (range) q.set('range', range)
  const s = q.toString()
  return s ? `?${s}` : ''
}

export const firewallKeys = {
  all: ['firewall'] as const,
  status: (sel: FwSelection, range: FwRange) =>
    ['firewall', 'status', sel, range] as const,
  series: (sel: FwSelection, range: FwRange) =>
    ['firewall', 'series', sel, range] as const,
  traffic: (sel: FwSelection) => ['firewall', 'traffic', sel] as const,
  breakdown: (range: FwRange) => ['firewall', 'breakdown', range] as const,
  rules: ['firewall', 'rules'] as const,
  bans: ['firewall', 'bans'] as const,
  settings: ['firewall', 'settings'] as const,
  audit: ['firewall', 'audit'] as const,
  scanners: ['firewall', 'scanners'] as const,
}

// A plain host is what the rule views pass; the traffic views pass a full selection.
function toSelection(sel: string | FwSelection): FwSelection {
  return typeof sel === 'string' ? { scope: sel || undefined } : sel
}

export function useFirewallBreakdown(range: FwRange) {
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.breakdown(range),
      queryFn: ({ signal }) =>
        call<FwBreakdown>(`/breakdown${query({}, range)}`, {
          signal: readSignal(signal),
        }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useFirewallStatus(sel: string | FwSelection, range: FwRange) {
  const scope = toSelection(sel)
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.status(scope, range),
      queryFn: ({ signal }) =>
        call<FwStatus>(`/status${query(scope, range)}`, {
          signal: readSignal(signal),
        }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useFirewallSeries(sel: string | FwSelection, range: FwRange) {
  const scope = toSelection(sel)
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.series(scope, range),
      queryFn: ({ signal }) =>
        call<FwSeriesPoint[]>(`/series${query(scope, range)}`, {
          signal: readSignal(signal),
        }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useFirewallTraffic(sel: string | FwSelection) {
  const scope = toSelection(sel)
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.traffic(scope),
      queryFn: ({ signal }) =>
        call<FwTraffic>(`/traffic${query(scope)}`, {
          signal: readSignal(signal),
        }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useFirewallRules() {
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.rules,
      queryFn: ({ signal }) =>
        call<FwRule[]>('/rules', { signal: readSignal(signal) }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useFirewallBans() {
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.bans,
      queryFn: ({ signal }) =>
        call<FwBan[]>('/bans', { signal: readSignal(signal) }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useFirewallScanners() {
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.scanners,
      queryFn: ({ signal }) =>
        call<FwSuspect[]>('/scanners', { signal: readSignal(signal) }),
      refetchInterval: REFRESH_MS,
    }),
  )
}

export function useDismissFirewallScanner() {
  return useInvalidating((ip: string) =>
    call<void>(`/scanners/${encodeURIComponent(ip)}`, json('DELETE')),
  )
}

export function useFirewallSettings() {
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.settings,
      queryFn: ({ signal }) =>
        call<FwSettings>('/settings', { signal: readSignal(signal) }),
    }),
  )
}

export function useFirewallAudit() {
  return useQuery(
    queryOptions({
      queryKey: firewallKeys.audit,
      queryFn: ({ signal }) =>
        call<FwAuditEntry[]>('/audit?limit=100', {
          signal: readSignal(signal),
        }),
    }),
  )
}

function useInvalidating<V, R>(fn: (v: V) => Promise<R>) {
  return useApiMutation({
    fn: fn,
    invalidate: [firewallKeys.all],
  })
}

function json(method: string, body?: unknown): RequestInit {
  return { method, body: body === undefined ? undefined : JSON.stringify(body) }
}

function forceSuffix(force?: boolean): string {
  return force ? '?force=true' : ''
}

export interface RuleWrite {
  rule: FwRuleInput
  force?: boolean
}

export function useCreateFirewallRule() {
  return useInvalidating(({ rule, force }: RuleWrite) =>
    call<FwRule>(`/rules${forceSuffix(force)}`, json('POST', rule)),
  )
}

/** Replays recent requests against a rule; nothing is saved. */
export function usePreviewFirewallRule() {
  return useApiMutation({
    fn: (rule: FwRuleInput) =>
      call<FwPreview>('/rules/preview', json('POST', rule)),
    invalidate: [],
  })
}

export function useUpdateFirewallRule() {
  return useInvalidating(({ id, rule, force }: RuleWrite & { id: string }) =>
    call<FwRule>(
      `/rules/${encodeURIComponent(id)}${forceSuffix(force)}`,
      json('PUT', rule),
    ),
  )
}

export function useDeleteFirewallRule() {
  return useInvalidating((id: string) =>
    call<void>(`/rules/${encodeURIComponent(id)}`, json('DELETE')),
  )
}

export function useReorderFirewallRules() {
  return useInvalidating((ids: string[]) =>
    call<FwRule[]>('/rules/order', json('POST', { ids })),
  )
}

export interface IpEntry {
  ip: string
  scope?: string
  note?: string
  force?: boolean
}

export function useBlockFirewallIp() {
  return useInvalidating(({ force, ...body }: IpEntry) =>
    call<FwRule>(`/block${forceSuffix(force)}`, json('POST', body)),
  )
}

export function useAllowFirewallIp() {
  return useInvalidating(({ ip, scope, note }: IpEntry) =>
    call<FwRule>('/allow', json('POST', { ip, scope, note })),
  )
}

export function useLiftFirewallBan() {
  return useInvalidating((ip: string) =>
    call<void>(`/bans/${encodeURIComponent(ip)}`, json('DELETE')),
  )
}

export type FwSettingsInput = Pick<
  FwSettings,
  'bot_mode' | 'ai_bot_mode' | 'ai_bot_agents' | 'bans_enabled'
> &
  Partial<
    Pick<
      FwSettings,
      'verified_bots' | 'verified_clients' | 'scanner_mode' | 'scanner_paths'
    >
  >

export function useSaveFirewallSettings() {
  return useInvalidating((s: FwSettingsInput) =>
    call<FwSettings>('/settings', json('PUT', s)),
  )
}

export function useStartFirewallAttack() {
  return useInvalidating((b: { minutes: number; challenge: boolean }) =>
    call<unknown>('/attack-mode', json('POST', b)),
  )
}

export function useStopFirewallAttack() {
  return useInvalidating(() => call<unknown>('/attack-mode', json('DELETE')))
}
