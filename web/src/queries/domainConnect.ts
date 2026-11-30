// Approve-at-provider flow. The start route is a later backend slice; the UI
// only reaches this when detection reports domain_connect.flow === true.

import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const DOMAIN_CONNECT_START_PATH = '/api/v1/domains/domain-connect/start'

/** POSTs the domain, then opens the provider approval page in a new tab. */
export async function startDomainConnectApply(
  domain: string,
  kind: 'mail' | 'app',
): Promise<string> {
  const res = await fetch(DOMAIN_CONNECT_START_PATH, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ domain, kind }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `domain connect failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as { url?: string }
  const url = typeof body.url === 'string' ? body.url : ''
  if (!/^https:\/\//i.test(url)) {
    throw new ApiError(502, 'domain connect returned no approval link')
  }
  window.open(url, '_blank', 'noopener,noreferrer')
  return url
}

// ADR 091 sync flow: /api/v1/domains/{domain}/dns/connect/*.
export type DomainConnectKind = 'app' | 'preview'

export interface DomainConnectConflict {
  type: string
  name: string
  value: string
}

export interface DomainConnectStatus {
  enabled: boolean
  available: boolean
  provider_name?: string
  zone?: string
  last_result?: { error?: string }
  dns_status?: string
  dns_ok: boolean
}

export interface DomainConnectStart {
  url?: string
  provider_name?: string
  kind: DomainConnectKind
  needs_confirm?: boolean
  conflicts?: DomainConnectConflict[]
}

export interface DomainConnectStartInput {
  domain: string
  kind: DomainConnectKind
  confirm: boolean
}

const dcBase = (domain: string) =>
  `/api/v1/domains/${encodeURIComponent(domain)}/dns/connect`

export const domainConnectKeys = {
  status: (domain: string, kind: DomainConnectKind) =>
    ['domain-connect', 'status', domain, kind] as const,
}

export function useDomainConnectStatus(
  domain: string,
  kind: DomainConnectKind,
  opts: { enabled: boolean; pollMs: number | false },
) {
  return useQuery({
    queryKey: domainConnectKeys.status(domain, kind),
    queryFn: async (): Promise<DomainConnectStatus> => {
      const res = await fetch(`${dcBase(domain)}/status?kind=${kind}`)
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `domain connect status failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as DomainConnectStatus
    },
    enabled: opts.enabled,
    refetchInterval: opts.pollMs,
    retry: false,
  })
}

// A 409 carries the records a start would replace, so it is returned, not thrown.
export function useStartDomainConnect() {
  return useApiMutation<DomainConnectStart, DomainConnectStartInput>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async (input) => {
      const res = await fetch(`${dcBase(input.domain)}/start`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ kind: input.kind, confirm: input.confirm }),
      })
      if (res.ok || res.status === 409) {
        return (await res.json()) as DomainConnectStart
      }
      throw new ApiError(
        res.status,
        await readErrorMessage(res, `domain connect failed: ${res.status}`),
      )
    },
  })
}
