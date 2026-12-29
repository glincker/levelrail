// The operator's own root CA certificates, /api/v1/tls/trust (root only).
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface TrustedCa {
  id: string
  name: string
  fingerprint: string
  subject: string
  not_after: string
  created_at: string
  created_by: string
  pem: string
}

export interface TrustedCaList {
  anchors: TrustedCa[] | null
  generation: number
  bundle_path?: string
}

export interface AddTrustedCaResult {
  anchor: TrustedCa
  dry_run: boolean
  warnings: string[] | null
}

export const TRUST_BUNDLE_URL = '/api/v1/tls/trust/bundle.pem'

export const trustedCaKeys = {
  all: ['trusted-cas'] as const,
}

async function ensureOk(res: Response, what: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

export function trustedCasQueryOptions() {
  return queryOptions({
    queryKey: trustedCaKeys.all,
    queryFn: async ({ signal }) => {
      const res = await ensureOk(
        await fetch('/api/v1/tls/trust', { signal: readSignal(signal) }),
        'fetch trusted CAs',
      )
      return (await res.json()) as TrustedCaList
    },
    // A 403 means "not root", which retrying cannot change.
    retry: (count, error) =>
      count < 2 && !(error instanceof ApiError && error.status === 403),
    staleTime: 10_000,
  })
}

export function useAddTrustedCa() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: { name: string; pem: string; dryRun: boolean }) => {
      const res = await ensureOk(
        await fetch('/api/v1/tls/trust', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            name: v.name,
            pem: v.pem,
            dry_run: v.dryRun,
          }),
        }),
        'add trusted CA',
      )
      return (await res.json()) as AddTrustedCaResult
    },
    // A dry run changes nothing, so it refetches nothing.
    invalidate: (v) => (v.dryRun ? [] : [trustedCaKeys.all]),
  })
}

export function useRemoveTrustedCa() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (id: string) => {
      await ensureOk(
        await fetch(`/api/v1/tls/trust/${encodeURIComponent(id)}`, {
          method: 'DELETE',
        }),
        'remove trusted CA',
      )
    },
    invalidate: [trustedCaKeys.all],
  })
}

// ref: 8e42eb55236c
