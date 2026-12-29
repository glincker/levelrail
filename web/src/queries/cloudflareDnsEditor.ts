// Matches /api/v1/cloudflare/zones/{zone}/dns. Every wire shape of the editor lives here.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export const DNS_TYPES = [
  'A',
  'AAAA',
  'CNAME',
  'TXT',
  'MX',
  'NS',
  'SRV',
  'CAA',
] as const
export type DnsType = (typeof DNS_TYPES)[number]
export type DnsFormat = 'bind' | 'json'
export type ImportMode = 'merge' | 'replace'

export interface DnsRecord {
  id: string
  type: string
  name: string
  content: string
  ttl: number
  proxied: boolean
  priority?: number
  comment?: string
  managed_by: 'levelrail' | null
  modified_at: string
}

export interface DnsRecordInput {
  type: string
  name: string
  content: string
  ttl: number
  proxied: boolean
  priority?: number
  comment?: string
}

export interface DnsChange {
  before: DnsRecord
  after: DnsRecord
}

export interface DnsPlan {
  create: DnsRecord[]
  update: DnsChange[]
  delete: DnsRecord[]
}

export interface StepUpNeed {
  required: boolean
  reason?: string
}

export interface DnsImportResult {
  plan: DnsPlan
  applied: boolean
  errors: { name: string; type: string; error: string }[]
  critical?: boolean
  step_up?: StepUpNeed
}

export type DnsDryRun = DnsImportResult

export const dnsKey = (zone: string) => ['cloudflare', 'dns', zone] as const

const base = (zone: string) =>
  `/api/v1/cloudflare/zones/${encodeURIComponent(zone)}/dns`

export const isNotManaged = (e: unknown) => hasCode(e, 'not_managed')
export const isDnsConflict = (e: unknown) => hasCode(e, 'conflict')
export const isStale = (e: unknown) => hasCode(e, 'stale')
export const isDnsUnavailable = isCfUnavailable

export const dnsRecordsQueryOptions = (zone: string) => ({
  ...cfCache('slow'),
  queryKey: dnsKey(zone),
  queryFn: ({ signal }: { signal: AbortSignal }) =>
    cfRequest<{ items: DnsRecord[] }>(base(zone), {
      signal,
      fallbackMessage: 'Could not load DNS records',
    }),
  enabled: zone !== '',
  retry: false,
})

export function useDnsRecords(zone: string) {
  return useQuery(dnsRecordsQueryOptions(zone))
}

export interface DnsWriteVars {
  zone: string
  id?: string
  body: DnsRecordInput | Partial<DnsRecordInput>
  force?: boolean
  // Sent on PATCH so a record changed elsewhere answers 409 stale.
  modified_at?: string
}

export function useSaveDnsRecord() {
  return useApiMutation<DnsRecord, DnsWriteVars>({
    meta: { errorToast: false },
    fn: ({ zone, id, body, force, modified_at }) =>
      cfRequest<DnsRecord>(
        `${base(zone)}${id ? `/${encodeURIComponent(id)}` : ''}${force ? '?force=true' : ''}`,
        {
          method: id ? 'PATCH' : 'POST',
          body: id && modified_at ? { ...body, modified_at } : body,
          fallbackMessage: 'Could not save the DNS record',
        },
      ),
    invalidate: (v) => [dnsKey(v.zone)],
  })
}

export interface DnsDryRunVars {
  zone: string
  id?: string
  body?: DnsRecordInput | Partial<DnsRecordInput>
  force?: boolean
  del?: boolean
}

// Create and patch carry dry_run in the body, delete only in the query.
export function dnsDryRun({
  zone,
  id,
  body,
  force,
  del,
}: DnsDryRunVars): Promise<DnsDryRun> {
  const query = [del ? 'dry_run=true' : '', force ? 'force=true' : '']
    .filter(Boolean)
    .join('&')
  return cfRequest<DnsDryRun>(
    `${base(zone)}${id ? `/${encodeURIComponent(id)}` : ''}${query ? `?${query}` : ''}`,
    {
      method: del ? 'DELETE' : id ? 'PATCH' : 'POST',
      body: del ? undefined : { ...body, dry_run: true },
      fallbackMessage: 'Could not preview the DNS change',
    },
  )
}

export function useDnsDryRun() {
  return useApiMutation<DnsDryRun, DnsDryRunVars>({
    meta: { errorToast: false },
    fn: dnsDryRun,
    invalidate: () => [],
  })
}

export function useDeleteDnsRecord() {
  return useApiMutation<unknown, { zone: string; id: string; force?: boolean }>(
    {
      meta: { errorToast: false },
      fn: ({ zone, id, force }) =>
        cfRequest(
          `${base(zone)}/${encodeURIComponent(id)}${force ? '?force=true' : ''}`,
          {
            method: 'DELETE',
            fallbackMessage: 'Could not delete the DNS record',
          },
        ),
      invalidate: (v) => [dnsKey(v.zone)],
    },
  )
}

export async function fetchDnsExport(
  zone: string,
  format: DnsFormat,
): Promise<string> {
  const res = await fetch(`${base(zone)}/export?format=${format}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `Could not export DNS: ${res.status}`),
    )
  }
  return res.text()
}

export interface DnsImportVars {
  zone: string
  format: DnsFormat
  content: string
  mode: ImportMode
  dry_run: boolean
}

export function useImportDns() {
  return useApiMutation<DnsImportResult, DnsImportVars>({
    meta: { errorToast: false },
    fn: ({ zone, ...body }) =>
      cfRequest<DnsImportResult>(`${base(zone)}/import`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not import DNS records',
      }),
    // A dry run changes nothing, so only an applied import refreshes the list.
    invalidate: (v) => (v.dry_run ? [] : [dnsKey(v.zone)]),
  })
}

// ref: 22d1dc2a4189
