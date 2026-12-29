// Company CA signing requests, /api/v1/tls/library-requests (root only).
import { queryOptions } from '@tanstack/react-query'
import { certificatesKeys } from './certificates'
import {
  ensureOk,
  getJSON,
  retry,
  sendJSON,
  tlsLibraryKeys,
} from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export const KEY_ALGORITHMS = ['ecdsa-p256', 'rsa2048', 'rsa3072'] as const
export type KeyAlgorithm = (typeof KEY_ALGORITHMS)[number]

export interface CertRequest {
  id: string
  name: string
  sans: string[] | null
  key_algorithm: string
  status: string
  csr_pem: string
  created_by: string
  created_at: string
  completed_cert_id?: string
}

export interface NewCertRequest {
  name: string
  sans: string[]
  key_algorithm: KeyAlgorithm
  organization: string
  org_unit: string
}

const BASE = '/api/v1/tls/library-requests'
const requestPath = (id: string) => `${BASE}/${encodeURIComponent(id)}`
const requestsKey = ['tls-library', 'requests'] as const

export function certRequestsQueryOptions() {
  return queryOptions({
    queryKey: requestsKey,
    queryFn: ({ signal }) =>
      getJSON<{ items: CertRequest[] | null }>(BASE, 'fetch requests', signal),
    retry,
    staleTime: 10_000,
  })
}

export function useCreateCertRequest() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: NewCertRequest) => {
      const res = await ensureOk(
        await sendJSON(BASE, 'POST', v),
        'create request',
      )
      return (await res.json()) as CertRequest
    },
    invalidate: [requestsKey],
  })
}

export function useCompleteCertRequest(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: { cert: string; chain: string }) => {
      await ensureOk(
        await sendJSON(`${requestPath(id)}/complete`, 'POST', v),
        'upload signed certificate',
      )
    },
    invalidate: [tlsLibraryKeys.all, certificatesKeys.all],
  })
}

export function useCancelCertRequest() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (id: string) => {
      await ensureOk(
        await fetch(requestPath(id), { method: 'DELETE' }),
        'cancel request',
      )
    },
    invalidate: [requestsKey],
  })
}

/** Removes a cancelled or expired row. The server refuses any other status. */
export function useRemoveCertRequest() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (id: string) => {
      await ensureOk(
        await fetch(`${requestPath(id)}/record`, { method: 'DELETE' }),
        'remove request',
      )
    },
    invalidate: [requestsKey],
  })
}

// ref: 774bde187656
