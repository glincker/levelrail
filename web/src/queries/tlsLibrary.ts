// The own certificates library, /api/v1/tls/library (root only). Keys are input only.
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { certificatesKeys } from './certificates'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface OwnCert {
  id: string
  name: string
  status: string
  active_version: number
  sans: string[] | null
  issuer: string
  not_before: string
  not_after: string
  days_left: number
  expired: boolean
  fingerprint: string
  created_at: string
  created_by: string
  served_hosts: string[] | null
  no_longer_covered?: string[] | null
  swap_check?: SwapHostResult[] | null
  swap_warning?: string
}

export interface OwnCertList {
  items: OwnCert[] | null
  dashboard_host?: string
}

export interface DashboardCertResult {
  domain: string
  previous_domain?: string
  cert_id: string
  cert_name: string
  dry_run?: boolean
  swap_check?: SwapHostResult[] | null
  swap_warning?: string
}

export interface SwapHostResult {
  host: string
  ok: boolean
  detail?: string
}

export interface OwnCertVersion {
  version: number
  active: boolean
  sans: string[] | null
  issuer: string
  not_after: string
  expired: boolean
  fingerprint: string
  created_at: string
}

export interface OwnCertValidation {
  valid: boolean
  report: {
    key_matches: boolean
    chain_reordered: boolean
    chain_length: number
    trusted: boolean
    trust_problem?: string
    issuer?: string
    not_after: string
    days_left: number
    expired: boolean
    sans: string[] | null
    errors: string[] | null
    warnings: string[] | null
  }
  impact: {
    newly_covered: string[] | null
    shadowed_by_app_upload: string[] | null
    conflicts: { host: string; cert_id: string; wins: boolean }[] | null
    no_longer_covered?: string[] | null
    moves_to_automatic?: string[] | null
    chain_or_issuer_changes?: HostChange[] | null
  }
}

export interface HostChange {
  host: string
  cert_id: string
  from_issuer: string
  to_issuer: string
  chain_changed: boolean
}

export const lostHostsOf = (preview: OwnCertValidation | null): string[] =>
  preview?.impact.no_longer_covered ?? []

export const LOST_HOSTS_CODE = 'tls_library_lost_hosts'
export const SWAP_FAILED_CODE = 'tls_library_swap_failed'

/** The 409 lost hosts preview and the 502 failed handshake result share one error type. */
export interface SwapErrorBody {
  code?: string
  report?: OwnCertValidation['report']
  impact?: OwnCertValidation['impact']
  rolled_back?: boolean
  active_version?: number
  swap_check?: SwapHostResult[] | null
}

export class SwapError extends ApiError {
  readonly body: SwapErrorBody | null
  constructor(status: number, message: string, body: SwapErrorBody | null) {
    super(status, message)
    this.name = 'SwapError'
    this.body = body
  }
}

export interface SwapOptions {
  confirmLostHosts?: boolean
  skipCheck?: boolean
}

export interface OwnCertCoverage {
  enabled: boolean
  hosts:
    | {
        host: string
        source: 'app_upload' | 'library' | 'automatic'
        cert_id?: string
        cert_name?: string
      }[]
    | null
  uncovered: string[] | null
}

export interface OwnCertUpload {
  id?: string
  name: string
  cert: string
  key: string
  chain: string
}

export const tlsLibraryKeys = {
  all: ['tls-library'] as const,
  list: ['tls-library', 'list'] as const,
  coverage: ['tls-library', 'coverage'] as const,
  versions: (id: string) => ['tls-library', 'versions', id] as const,
}

const BASE = '/api/v1/tls/library'

const certPath = (id: string) => `${BASE}/${encodeURIComponent(id)}`

async function ensureSwapOk(res: Response, what: string): Promise<Response> {
  if (res.ok) return res
  const body = (await res
    .clone()
    .json()
    .catch(() => null)) as SwapErrorBody | null
  throw new SwapError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
    body,
  )
}

const swapFields = (v: SwapOptions) => ({
  ...(v.confirmLostHosts ? { confirm_lost_hosts: true } : {}),
  ...(v.skipCheck ? { swap_check: false } : {}),
})

export async function ensureOk(res: Response, what: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

export async function getJSON<T>(
  path: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  const res = await ensureOk(
    await fetch(path, { signal: readSignal(signal) }),
    what,
  )
  return (await res.json()) as T
}

export const sendJSON = (path: string, method: string, body: unknown) =>
  fetch(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })

// A 403 means "not root", which retrying cannot change.
export const retry = (count: number, error: Error) =>
  count < 2 && !(error instanceof ApiError && error.status === 403)

export function ownCertsQueryOptions() {
  return queryOptions({
    queryKey: tlsLibraryKeys.list,
    queryFn: ({ signal }) =>
      getJSON<OwnCertList>(BASE, 'fetch own certificates', signal),
    retry,
    staleTime: 10_000,
  })
}

export function ownCertCoverageQueryOptions() {
  return queryOptions({
    queryKey: tlsLibraryKeys.coverage,
    queryFn: ({ signal }) =>
      getJSON<OwnCertCoverage>(`${BASE}/coverage`, 'fetch coverage', signal),
    retry,
    staleTime: 10_000,
  })
}

export function ownCertVersionsQueryOptions(id: string) {
  return queryOptions({
    queryKey: tlsLibraryKeys.versions(id),
    queryFn: ({ signal }) =>
      getJSON<{ versions: OwnCertVersion[] | null }>(
        `${certPath(id)}/versions`,
        'fetch versions',
        signal,
      ),
    retry,
  })
}

const changed = () => [tlsLibraryKeys.all, certificatesKeys.all]
// Kept literal so this module does not import the https status queries.
const httpsKey = ['ingress-settings', 'https'] as const

// gcTime 0: the variables hold the private key, so drop them with the observer.
export function useValidateOwnCert() {
  return useApiMutation({
    meta: { errorToast: false },
    gcTime: 0,
    fn: async (v: OwnCertUpload) => {
      const res = await ensureOk(
        await sendJSON(`${BASE}/validate`, 'POST', {
          name: v.name,
          cert: v.cert,
          key: v.key,
          chain: v.chain,
          cert_id: v.id ?? '',
          dry_run: true,
        }),
        'check certificate',
      )
      return (await res.json()) as OwnCertValidation
    },
    invalidate: [],
  })
}

export function useSaveOwnCert() {
  return useApiMutation({
    meta: { errorToast: false },
    gcTime: 0,
    fn: async (v: OwnCertUpload & SwapOptions) => {
      const res = await ensureSwapOk(
        await sendJSON(v.id ? certPath(v.id) : BASE, v.id ? 'PUT' : 'POST', {
          name: v.name,
          cert: v.cert,
          key: v.key,
          chain: v.chain,
          ...swapFields(v),
        }),
        'save certificate',
      )
      return (await res.json()) as OwnCert
    },
    invalidate: changed,
  })
}

export function usePreviewRollback(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (version: number) => {
      const res = await ensureOk(
        await sendJSON(`${certPath(id)}/rollback`, 'POST', {
          version,
          dry_run: true,
        }),
        'preview roll back',
      )
      return (await res.json()) as OwnCertValidation
    },
    invalidate: [],
  })
}

export function useRollbackOwnCert(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: { version: number } & SwapOptions) => {
      const res = await ensureSwapOk(
        await sendJSON(`${certPath(id)}/rollback`, 'POST', {
          version: v.version,
          ...swapFields(v),
        }),
        'roll back certificate',
      )
      return (await res.json()) as OwnCert
    },
    invalidate: changed,
  })
}

export function useRemoveOwnCert() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (id: string) => {
      await ensureOk(
        await fetch(certPath(id), { method: 'DELETE' }),
        'remove certificate',
      )
    },
    invalidate: changed,
  })
}

// Serves one library certificate on the dashboard host; an empty domain lets the server pick a covered name.
export function useUseOwnCertForDashboard() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: { id: string; domain?: string }) => {
      const res = await ensureSwapOk(
        await sendJSON(`${certPath(v.id)}/dashboard`, 'POST', {
          ...(v.domain ? { domain: v.domain } : {}),
        }),
        'use certificate for the dashboard',
      )
      return (await res.json()) as DashboardCertResult
    },
    invalidate: () => [...changed(), httpsKey],
  })
}

// usedBy splits the hosts a certificate serves into the dashboard and app hosts.
export function usedBy(
  cert: OwnCert,
  dashboardHost: string | undefined,
): { dashboard: boolean; apps: number } {
  const hosts = cert.served_hosts ?? []
  const dash = dashboardHost?.toLowerCase()
  const dashboard = !!dash && hosts.some((h) => h.toLowerCase() === dash)
  return { dashboard, apps: hosts.length - (dashboard ? 1 : 0) }
}

// ref: 8672450f2e99

// The library certificate that serves host, if any. Hosts it serves are
// renewed by uploading a new version, never by ACME.
export function libraryCertForHost(
  items: OwnCert[] | null | undefined,
  host: string | undefined,
): OwnCert | undefined {
  if (!host) return undefined
  const h = host.toLowerCase()
  return (items ?? []).find((c) =>
    (c.served_hosts ?? []).some((s) => s.toLowerCase() === h),
  )
}
