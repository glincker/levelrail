// GET /api/v1/domains/{domain}/tls-check: TLS 1.0 to 1.3 handshakes against the served domain.

import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface TlsVersionResult {
  version: string
  accepted: boolean
  cipher?: string
  error?: string
}

export interface TlsChainCert {
  subject: string
  issuer: string
  not_after: string
}

export interface DomainTlsCheck {
  domain: string
  versions: TlsVersionResult[]
  chain?: TlsChainCert[]
  note?: string
}

export async function fetchDomainTlsCheck(
  domain: string,
): Promise<DomainTlsCheck> {
  const res = await fetch(
    `/api/v1/domains/${encodeURIComponent(domain)}/tls-check`,
    { cache: 'no-store' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `tls check failed: ${res.status}`),
    )
  }
  return (await res.json()) as DomainTlsCheck
}

export function useDomainTlsCheck() {
  return useApiMutation<DomainTlsCheck, string>({
    fn: fetchDomainTlsCheck,
    invalidate: [],
  })
}

// ref: e6dc582a69a7
