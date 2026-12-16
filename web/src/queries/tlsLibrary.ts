// The own certificates library, /api/v1/tls/library (root only). Keys are input only.
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { certificatesKeys } from './certificates'
import { useApiMutation } from './useApiMutation'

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
  }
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

async function ensureOk(res: Response, what: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

async function getJSON<T>(path: string, what: string): Promise<T> {
  const res = await ensureOk(await fetch(path), what)
  return (await res.json()) as T
}

const sendJSON = (path: string, method: string, body: unknown) =>
  fetch(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })

// A 403 means "not root", which retrying cannot change.
const retry = (count: number, error: Error) =>
  count < 2 && !(error instanceof ApiError && error.status === 403)

export function ownCertsQueryOptions() {
  return queryOptions({
    queryKey: tlsLibraryKeys.list,
    queryFn: () =>
      getJSON<{ items: OwnCert[] | null }>(BASE, 'fetch own certificates'),
    retry,
    staleTime: 10_000,
  })
}

export function ownCertCoverageQueryOptions() {
  return queryOptions({
    queryKey: tlsLibraryKeys.coverage,
    queryFn: () =>
      getJSON<OwnCertCoverage>(`${BASE}/coverage`, 'fetch coverage'),
    retry,
    staleTime: 10_000,
  })
}

export function ownCertVersionsQueryOptions(id: string) {
  return queryOptions({
    queryKey: tlsLibraryKeys.versions(id),
    queryFn: () =>
      getJSON<{ versions: OwnCertVersion[] | null }>(
        `${certPath(id)}/versions`,
        'fetch versions',
      ),
    retry,
  })
}

const changed = () => [tlsLibraryKeys.all, certificatesKeys.all]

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
    fn: async (v: OwnCertUpload) => {
      const res = await ensureOk(
        await sendJSON(v.id ? certPath(v.id) : BASE, v.id ? 'PUT' : 'POST', {
          name: v.name,
          cert: v.cert,
          key: v.key,
          chain: v.chain,
        }),
        'save certificate',
      )
      return (await res.json()) as OwnCert
    },
    invalidate: changed,
  })
}

export function useRollbackOwnCert(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (version: number) => {
      await ensureOk(
        await sendJSON(`${certPath(id)}/rollback`, 'POST', { version }),
        'roll back certificate',
      )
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

// ref: 8672450f2e99
