// The one-click DNS fix: composes the publish dry run (tunnel_publish.go) and
// the go-live plan and run routes (go_live_handlers.go). No routes of its own.

import { apiRequest } from '../lib/apiRequest'
import type { PublishResult } from './tunnelPublish'

export interface FixRecord {
  name: string
  type: string
  value: string
}

export interface DnsFixPlan {
  method: 'record' | 'tunnel' | 'exists' | 'none'
  /** What will be written. */
  next: string[]
  /** What it overwrites; non-empty needs a confirm. */
  old: string[]
  replaceConnector: boolean
  planHash?: string
  message?: string
}

interface FixDns {
  domain: string
  dns: string
  planned?: string
  message?: string
  record?: FixRecord
  replaced?: FixRecord[]
}

interface FixGoLive {
  dns?: FixDns[]
  plan_hash?: string
}

export const domainDnsFixKeys = {
  plan: (app: string, domain: string) => ['dns-fix', app, domain] as const,
}

// Only this name's record: no www partner or redirect is written along with it.
const AUTOMATION = {
  auto_dns: true,
  attach_www_counterpart: false,
  www_policy: 'off',
  verify_after: false,
} as const

const line = (domain: string, r: FixRecord) =>
  `${r.type} ${domain} -> ${r.value}`

function tunnelPlan(domain: string, p: PublishResult): DnsFixPlan {
  const needs = p.needs_confirm ?? []
  const dns = p.changes.find((c) => c.id === 'dns_record')
  const old = p.changes
    .filter((c) => c.action === 'replace' && c.detail)
    .map((c) => c.detail ?? '')
  return {
    method: 'tunnel',
    next: dns?.action === 'keep' ? [] : [`CNAME ${domain} -> ${p.tunnel_name}`],
    old: needs.length > 0 ? old : [],
    replaceConnector: needs.includes('connector'),
    planHash: p.plan_hash,
  }
}

function recordPlan(domain: string, res: FixGoLive): DnsFixPlan {
  const d = res.dns?.[0]
  const base = { old: [], next: [], replaceConnector: false }
  if (!d?.record) return { ...base, method: 'none', message: d?.message }
  if (d.planned === 'unchanged') return { ...base, method: 'exists' }
  return {
    ...base,
    method: 'record',
    next: [line(domain, d.record)],
    old: (d.replaced ?? []).map((r) => line(domain, r)),
    planHash: res.plan_hash,
  }
}

export async function planDnsFix(
  app: string,
  domain: string,
): Promise<DnsFixPlan> {
  // Refused when no tunnel can serve this name; a record is offered instead.
  const publish = await apiRequest<PublishResult>('/api/v1/domains/publish', {
    method: 'POST',
    body: { app_id: app, hostname: domain, dry_run: true },
    fallbackMessage: 'Could not plan the tunnel',
  }).catch(() => null)
  if (publish && !publish.manual && publish.advice.recommended === 'tunnel') {
    return tunnelPlan(domain, publish)
  }
  const out = await apiRequest<{ plans: FixGoLive[] }>(
    `/api/v1/apps/${encodeURIComponent(app)}/domains/go-live/plan`,
    {
      method: 'POST',
      body: { domain, automation: AUTOMATION },
      fallbackMessage: 'Could not plan the record',
    },
  )
  return recordPlan(domain, out.plans[0] ?? {})
}

/** Writes the planned record; throws with the server's reason when nothing was written. */
export async function applyDnsRecord(
  app: string,
  domain: string,
  replace: boolean,
  planHash?: string,
): Promise<void> {
  const out = await apiRequest<FixGoLive>(
    `/api/v1/apps/${encodeURIComponent(app)}/domains/${encodeURIComponent(domain)}/go-live`,
    {
      method: 'POST',
      body: {
        dns: 'auto',
        replace,
        plan_hash: planHash,
        automation: AUTOMATION,
      },
      fallbackMessage: 'Could not create the record',
    },
  )
  const d = out.dns?.[0]
  if (!d || !['created', 'updated', 'unchanged'].includes(d.dns)) {
    throw new Error(d?.message ?? 'no record was written')
  }
}

// ref: 9965c37f41b3
