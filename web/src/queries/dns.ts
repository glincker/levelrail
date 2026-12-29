import {
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { sourceParam, type SourceFilter } from '../lib/cloudflareSource'
import type {
  DnsDelegationResponse,
  DnsDiscoverResult,
  DnsHealthCheck,
  DnsIssue,
  DnsPlanResult,
  DnsPropagation,
  DnsRecordKey,
  DnsRecordSet,
  DnsRecordsResponse,
  DnsRecordWrite,
  DnsTemplate,
  DnsZone,
  DnsZoneDetail,
  DnsZoneOverview,
  DnsZonesResponse,
} from '../types/dns'
import { readSignal } from '../lib/apiRequest'

/** DnsApiError keeps the conflict list a 409 carries alongside its message. */
export class DnsApiError extends ApiError {
  readonly issues: DnsIssue[]
  constructor(status: number, message: string, issues: DnsIssue[]) {
    super(status, message)
    this.name = 'DnsApiError'
    this.issues = issues
  }
}

export const dnsKeys = {
  all: ['dns'] as const,
  zones: () => [...dnsKeys.all, 'zones'] as const,
  zone: (zone: string) => [...dnsKeys.all, 'zone', zone] as const,
  records: (zone: string) => [...dnsKeys.zone(zone), 'records'] as const,
  delegation: (zone: string) => [...dnsKeys.zone(zone), 'delegation'] as const,
  templates: () => [...dnsKeys.all, 'templates'] as const,
  healthChecks: () => [...dnsKeys.all, 'health-checks'] as const,
  check: (name: string, type: string, zone: string) =>
    [...dnsKeys.all, 'check', name, type, zone] as const,
}

const zoneBase = (zone: string) =>
  `/api/v1/dns/zones/${encodeURIComponent(zone)}`

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as {
      error?: string
      issues?: DnsIssue[]
    } | null
    throw new DnsApiError(
      res.status,
      body?.error ?? `request failed: ${res.status}`,
      body?.issues ?? [],
    )
  }
  return (await res.json()) as T
}

function json(method: string, body?: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  }
}

export const dnsZonesQueryOptions = (source: SourceFilter = 'all') =>
  queryOptions({
    queryKey:
      source === 'all'
        ? dnsKeys.zones()
        : [...dnsKeys.zones(), 'source', source],
    queryFn: ({ signal }) =>
      request<DnsZonesResponse>(`/api/v1/dns/zones${sourceParam(source)}`, {
        signal: readSignal(signal),
      }),
    staleTime: 30_000,
    // Team members get 403; retrying it only delays the calm empty state.
    retry: (n, e) => !(e instanceof ApiError && e.status === 403) && n < 2,
  })

export const dnsZoneQueryOptions = (zone: string) =>
  queryOptions({
    queryKey: dnsKeys.zone(zone),
    queryFn: ({ signal }) =>
      request<DnsZoneOverview>(zoneBase(zone), { signal: readSignal(signal) }),
    staleTime: 15_000,
  })

export const dnsZoneDetailQueryOptions = (provider: string, id: string) =>
  queryOptions({
    queryKey: [...dnsKeys.all, 'zone-detail', provider, id] as const,
    queryFn: ({ signal }) =>
      request<DnsZoneDetail>(
        `/api/v1/dns/zones/${encodeURIComponent(provider)}/${encodeURIComponent(id)}`,
        { signal: readSignal(signal) },
      ),
    staleTime: 15_000,
    retry: false,
  })

export interface DnsRecordFilter {
  provider: string
  type: string
  search: string
  source?: SourceFilter
}

/** Paged records from the list route; follows next_cursor. */
export function useDnsZoneRecords(
  zone: string,
  f: DnsRecordFilter,
  enabled: boolean,
) {
  return useInfiniteQuery({
    queryKey: [...dnsKeys.records(zone), 'paged', f] as const,
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) => {
      const q = new URLSearchParams({ provider: f.provider })
      if (f.type) q.set('type', f.type)
      if (f.search) q.set('search', f.search)
      if (f.source && f.source !== 'all') q.set('source', f.source)
      if (pageParam) q.set('cursor', pageParam)
      return request<DnsRecordsResponse>(
        `${zoneBase(zone)}/records?${q.toString()}`,
        { signal: readSignal(signal) },
      )
    },
    getNextPageParam: (last) => last.next_cursor || undefined,
    enabled,
    staleTime: 15_000,
  })
}

export const dnsRecordsQueryOptions = (
  zone: string,
  source: SourceFilter = 'all',
) =>
  queryOptions({
    queryKey:
      source === 'all'
        ? dnsKeys.records(zone)
        : [...dnsKeys.records(zone), 'source', source],
    queryFn: ({ signal }) => fetchAllZoneRecords(zone, source, signal),
    staleTime: 15_000,
  })

// A large zone pages its records; follow next_cursor so none are hidden. A repeated
// cursor ends the loop so a misbehaving server cannot spin it.
export async function fetchAllZoneRecords(
  zone: string,
  source: SourceFilter = 'all',
  signal?: AbortSignal,
): Promise<DnsRecordsResponse> {
  let out = await request<DnsRecordsResponse>(
    `${zoneBase(zone)}/records${sourceParam(source)}`,
    { signal: readSignal(signal) },
  )
  const seen = new Set<string>()
  while (out.next_cursor && !seen.has(out.next_cursor)) {
    seen.add(out.next_cursor)
    const q = new URLSearchParams({ cursor: out.next_cursor })
    if (source !== 'all') q.set('source', source)
    const next = await request<DnsRecordsResponse>(
      `${zoneBase(zone)}/records?${q.toString()}`,
      { signal: readSignal(signal) },
    )
    out = {
      ...next,
      records: [...out.records, ...next.records],
    }
  }
  return out
}

export const dnsTemplatesQueryOptions = () =>
  queryOptions({
    queryKey: dnsKeys.templates(),
    queryFn: ({ signal }) =>
      request<DnsTemplate[]>('/api/v1/dns/templates', {
        signal: readSignal(signal),
      }),
    staleTime: Infinity,
  })

export function useDnsDelegation(zone: string, enabled = true) {
  return useQuery({
    queryKey: dnsKeys.delegation(zone),
    queryFn: ({ signal }) =>
      request<DnsDelegationResponse>(`${zoneBase(zone)}/delegation`, {
        signal: readSignal(signal),
      }),
    enabled,
    staleTime: 20_000,
    retry: false,
  })
}

export function useDnsHealthChecks(enabled: boolean) {
  return useQuery({
    queryKey: dnsKeys.healthChecks(),
    queryFn: ({ signal }) =>
      request<DnsHealthCheck[]>('/api/v1/dns/health-checks', {
        signal: readSignal(signal),
      }),
    enabled,
    retry: false,
  })
}

export function useDnsCheck(name: string, type: string, zone: string) {
  return useQuery({
    queryKey: dnsKeys.check(name, type, zone),
    queryFn: ({ signal }) =>
      request<DnsPropagation>(
        `/api/v1/dns/check?${new URLSearchParams({ name, type, zone }).toString()}`,
        { signal: readSignal(signal) },
      ),
    enabled: name !== '',
    retry: false,
    staleTime: 0,
  })
}

export function useDnsDiscover(zone: string, names: string, enabled: boolean) {
  return useQuery({
    queryKey: [...dnsKeys.zone(zone), 'discover', names],
    queryFn: ({ signal }) =>
      request<DnsDiscoverResult>(
        `${zoneBase(zone)}/discover?${new URLSearchParams({ names }).toString()}`,
        { signal: readSignal(signal) },
      ),
    enabled,
    retry: false,
    staleTime: 60_000,
  })
}

function useInvalidateZone(zone: string) {
  const qc = useQueryClient()
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: dnsKeys.zone(zone) }),
      qc.invalidateQueries({ queryKey: dnsKeys.zones() }),
    ])
}

export function useCreateDnsZone() {
  const qc = useQueryClient()
  return useMutation<DnsZone, DnsApiError, { name: string }>({
    mutationFn: (input) => request('/api/v1/dns/zones', json('POST', input)),
    onSuccess: () => qc.invalidateQueries({ queryKey: dnsKeys.zones() }),
  })
}

export function useDeleteDnsZone(zone: string) {
  const qc = useQueryClient()
  return useMutation<
    { deleted: string },
    DnsApiError,
    { confirm: string; force: boolean }
  >({
    mutationFn: (input) => request(zoneBase(zone), json('DELETE', input)),
    onSuccess: () => qc.invalidateQueries({ queryKey: dnsKeys.all }),
  })
}

export function useSaveDnsRecord(zone: string) {
  const invalidate = useInvalidateZone(zone)
  return useMutation<
    DnsRecordWrite,
    DnsApiError,
    { record: DnsRecordSet; original?: DnsRecordKey }
  >({
    mutationFn: ({ record, original }) =>
      original
        ? request(
            `${zoneBase(zone)}/records`,
            json('PUT', { original, record }),
          )
        : request(`${zoneBase(zone)}/records`, json('POST', record)),
    onSuccess: invalidate,
  })
}

export function useDeleteDnsRecord(zone: string) {
  const invalidate = useInvalidateZone(zone)
  return useMutation<unknown, DnsApiError, DnsRecordKey & { force?: boolean }>({
    mutationFn: (k) => {
      // The API requires the record name repeated as confirm.
      const q = new URLSearchParams({
        name: k.name,
        type: k.type,
        confirm: k.name,
      })
      if (k.set_identifier) q.set('set_identifier', k.set_identifier)
      if (k.force) q.set('force', 'true')
      return request(`${zoneBase(zone)}/records?${q.toString()}`, {
        method: 'DELETE',
      })
    },
    onSuccess: invalidate,
  })
}

export interface DnsImportInput {
  format: 'json' | 'bind'
  content?: string
  records?: DnsRecordSet[]
  replace?: boolean
  apply?: boolean
  confirm?: string
}

export function useImportDnsRecords(zone: string) {
  const invalidate = useInvalidateZone(zone)
  return useMutation<DnsPlanResult, DnsApiError, DnsImportInput>({
    mutationFn: (input) =>
      request(`${zoneBase(zone)}/records/import`, json('POST', input)),
    onSuccess: (res) => (res.applied > 0 ? invalidate() : undefined),
  })
}

export function useApplyDnsTemplate(zone: string) {
  const invalidate = useInvalidateZone(zone)
  return useMutation<
    DnsPlanResult,
    DnsApiError,
    { id: string; params: Record<string, string>; apply: boolean }
  >({
    mutationFn: ({ id, ...body }) =>
      request(
        `${zoneBase(zone)}/templates/${encodeURIComponent(id)}`,
        json('POST', body),
      ),
    onSuccess: (res) => (res.applied > 0 ? invalidate() : undefined),
  })
}

export function useCreateDnsHealthCheck() {
  const qc = useQueryClient()
  return useMutation<DnsHealthCheck, DnsApiError, DnsHealthCheck>({
    mutationFn: (hc) => request('/api/v1/dns/health-checks', json('POST', hc)),
    onSuccess: () => qc.invalidateQueries({ queryKey: dnsKeys.healthChecks() }),
  })
}

export function useDeleteDnsHealthCheck() {
  const qc = useQueryClient()
  return useMutation<unknown, DnsApiError, string>({
    mutationFn: (id) =>
      request(`/api/v1/dns/health-checks/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: dnsKeys.healthChecks() }),
  })
}

export function exportDnsZoneUrl(zone: string, format: 'json' | 'bind') {
  return `${zoneBase(zone)}/records/export?format=${format}`
}
