// Matches /api/v1/cloudflare/zones/{zone}/dns. Every wire shape of the editor lives here.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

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

export interface DnsImportResult {
  plan: DnsPlan
  applied: boolean
  errors: { name: string; type: string; error: string }[]
}

export const dnsKey = (zone: string) => ['cloudflare', 'dns', zone] as const

const base = (zone: string) =>
  `/api/v1/cloudflare/zones/${encodeURIComponent(zone)}/dns`

// Only a record Levelrail does not manage answers 409 on a write.
export function isNotManaged(e: unknown): boolean {
  return e instanceof ApiError && e.status === 409
}

// Hide the tab body quietly when the feature is absent or not implemented.
export function isDnsUnavailable(e: unknown): boolean {
  return e instanceof ApiError && (e.status === 404 || e.status === 501)
}

export function useDnsRecords(zone: string) {
  return useQuery({
    queryKey: dnsKey(zone),
    queryFn: ({ signal }) =>
      apiRequest<{ items: DnsRecord[] }>(base(zone), {
        signal,
        fallbackMessage: 'Could not load DNS records',
      }),
    enabled: zone !== '',
    retry: false,
  })
}

export interface DnsWriteVars {
  zone: string
  id?: string
  body: DnsRecordInput | Partial<DnsRecordInput>
  force?: boolean
}

export function useSaveDnsRecord() {
  return useApiMutation<DnsRecord, DnsWriteVars>({
    meta: { errorToast: false },
    fn: ({ zone, id, body, force }) =>
      apiRequest<DnsRecord>(
        `${base(zone)}${id ? `/${encodeURIComponent(id)}` : ''}${force ? '?force=true' : ''}`,
        {
          method: id ? 'PATCH' : 'POST',
          body,
          fallbackMessage: 'Could not save the DNS record',
        },
      ),
    invalidate: (v) => [dnsKey(v.zone)],
  })
}

export function useDeleteDnsRecord() {
  return useApiMutation<unknown, { zone: string; id: string; force?: boolean }>(
    {
      meta: { errorToast: false },
      fn: ({ zone, id, force }) =>
        apiRequest(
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
      apiRequest<DnsImportResult>(`${base(zone)}/import`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not import DNS records',
      }),
    // A dry run changes nothing, so only an applied import refreshes the list.
    invalidate: (v) => (v.dry_run ? [] : [dnsKey(v.zone)]),
  })
}

// ref: 22d1dc2a4189
