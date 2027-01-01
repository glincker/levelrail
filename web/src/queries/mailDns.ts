// Mail DNS helper (internal/api/mail_dns.go): dry-run plan, hash-pinned apply
// and a live check. Mirrors internal/mailrecords wire shapes.

import { queryOptions, useQueries, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export type MailPlanAction = 'add' | 'unchanged' | 'replace' | 'refused'
export type MailCheckStatus = 'pass' | 'warn' | 'fail' | 'not_tested'

export interface MailRecordSet {
  name: string
  type: string
  ttl: number
  values: string[]
}

export interface MailPlanChange {
  action: MailPlanAction
  kind: string
  set: MailRecordSet
  // The record set found in the zone when it differs or already exists.
  before?: MailRecordSet
  reason?: string
}

export interface MailPlanNote {
  level: string
  code: string
  message: string
}

export interface MailPlan {
  domain: string
  hash: string
  changes: MailPlanChange[]
  notes?: MailPlanNote[]
  refusals?: string[]
  summary: Record<string, number>
  blocked: boolean
  delegation_warning?: boolean
  delegation_reason?: string
}

export interface MailApplyResult {
  applied: number
  plan: MailPlan
  records?: { name: string; type: string; action: string; ids: string[] }[]
}

export interface MailCheckItem {
  id: string
  status: MailCheckStatus
  message: string
  value?: string
}

export interface MailCheckReport {
  domain: string
  items: MailCheckItem[]
}

export interface MailDnsSpec {
  domain: string
  preset?: string
  mail_host?: string
  ipv4?: string
  ipv6?: string
  dkim_selector?: string
  dkim_public_key?: string
  replace_existing?: string[]
  // Limits the plan to these record kinds; an existing SPF record keeps its senders.
  only?: string[]
}

async function send<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `mail dns request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

function post<T>(
  path: string,
  body: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return send<T>(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal,
  })
}

export const planMailDns = (spec: MailDnsSpec, signal?: AbortSignal) =>
  post<MailPlan>('/api/v1/mail/dns/plan', spec, signal)

export const applyMailDns = (spec: MailDnsSpec, planHash: string) =>
  post<MailApplyResult>('/api/v1/mail/dns/apply', {
    ...spec,
    confirm: true,
    plan_hash: planHash,
  })

export function checkMailDns(spec: MailDnsSpec): Promise<MailCheckReport> {
  const q = new URLSearchParams({ domain: spec.domain })
  if (!spec.preset && spec.mail_host) q.set('mail_host', spec.mail_host)
  return send<MailCheckReport>(`/api/v1/mail/dns/check?${q.toString()}`)
}

// One live check per domain, shared between the daily panel and the checklist.
export const mailDnsCheckOptions = (domain: string) =>
  queryOptions({
    queryKey: ['mail', 'dns-check', domain] as const,
    queryFn: async () => {
      const r = await checkMailDns({ domain })
      return { ...r, domain, items: r.items ?? [] }
    },
    enabled: domain !== '',
    staleTime: 5 * 60_000,
    retry: false,
  })

export const useMailDnsChecks = (domains: string[]) =>
  useQueries({ queries: domains.map(mailDnsCheckOptions) })

export interface MailDnsApplied {
  domain: string
  entries:
    | {
        applied_at: string
        actor: string
        provider: string
        records: { name: string; type: string; action: string }[] | null
      }[]
    | null
}

export const mailDnsAppliedKey = ['mail-dns-applied'] as const

export function useMailDnsApplied(domain: string) {
  return useQuery({
    queryKey: [...mailDnsAppliedKey, domain],
    queryFn: ({ signal }) =>
      send<MailDnsApplied>(
        `/api/v1/mail/dns/applied?domain=${encodeURIComponent(domain)}`,
        { signal: readSignal(signal) },
      ),
    enabled: domain !== '',
    retry: false,
  })
}
