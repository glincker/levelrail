// GET/POST /api/v1/status-page/domain (internal/api/status_page_domain.go).
import {
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { shouldPollDomain } from '../lib/statusDomain'
import { statusPageKeys } from './statusPage'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface StatusDnsRecord {
  name: string
  type: string
  value: string
  ttl_seconds: number
}

export interface StatusDomainDns {
  status:
    | 'connected'
    | 'propagating'
    | 'resolves_elsewhere'
    | 'not_resolving'
    | 'unconfigured'
  resolved?: string[]
  record?: StatusDnsRecord
  wildcard_covered: boolean
  wildcard_name?: string
  provider?: string
  zone?: string
  can_apply: boolean
  message?: string
}

export interface StatusDomainCert {
  state: 'off' | 'upstream' | 'pending' | 'issued' | 'failed'
  issuer?: string
  not_after?: string
  days_left?: number
  error?: string
  explanation?: string
  hint?: string
  uploaded: boolean
  renewable: boolean
  next_safe_at?: string
  wildcard?: {
    domain: string
    not_after: string
    used: boolean
    note: string
  }
}

export interface StatusDomain {
  host: string
  enabled: boolean
  ready: boolean
  url?: string
  route: { state: 'unset' | 'off' | 'ok' | 'conflict'; message?: string }
  dns?: StatusDomainDns
  certificate?: StatusDomainCert
  http?: {
    state: 'ok' | 'failed' | 'skipped'
    status_code?: number
    message?: string
  }
}

export interface StatusDnsResult {
  domain: string
  dns: string
  planned?: string
  provider?: string
  zone?: string
  record?: StatusDnsRecord
  replaced?: StatusDnsRecord[]
  proxied?: boolean
  message?: string
}

const PATH = '/api/v1/status-page/domain'

function envMs(raw: unknown, fallback: number): number {
  const n = typeof raw === 'string' ? Number.parseInt(raw, 10) : NaN
  return Number.isFinite(n) && n > 0 ? n : fallback
}

const env = import.meta.env as Record<string, unknown>
const POLL_MS = envMs(env.VITE_STATUS_DOMAIN_POLL_MS, 10_000)
// Caps automatic checks so an idle tab never polls DNS forever.
const POLL_MAX = envMs(env.VITE_STATUS_DOMAIN_POLL_MAX, 60)

/** A 429 with the time the server will accept the call again (0 when unsaid). */
export class DomainRateLimit extends ApiError {
  readonly retryAt: number

  constructor(message: string, retryAfter: string | null) {
    super(429, message)
    const secs = Number(retryAfter)
    this.retryAt =
      Number.isFinite(secs) && secs > 0 ? Date.now() + secs * 1000 : 0
  }
}

export function retryAtOf(error: unknown): number {
  return error instanceof DomainRateLimit ? error.retryAt : 0
}

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    const message = await readErrorMessage(
      res,
      `status page domain: ${res.status}`,
    )
    if (res.status === 429) {
      throw new DomainRateLimit(message, res.headers.get('Retry-After'))
    }
    throw new ApiError(res.status, message)
  }
  return (await res.json()) as T
}

const post = (body: unknown): RequestInit => ({
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

export const statusDomainKey = [...statusPageKeys.all, 'domain'] as const

export function useStatusDomain(enabled = true) {
  return useQuery({
    queryKey: statusDomainKey,
    queryFn: ({ signal }) =>
      call<StatusDomain>(PATH, { signal: readSignal(signal) }),
    enabled,
    retry: false,
    refetchInterval: (query) =>
      shouldPollDomain(query.state.data) &&
      query.state.dataUpdateCount < POLL_MAX
        ? POLL_MS
        : false,
  })
}

async function recheck(queryClient: QueryClient) {
  const fresh = await call<StatusDomain>(`${PATH}?refresh=true`)
  queryClient.setQueryData(statusDomainKey, fresh)
  return fresh
}

export function useRecheckStatusDomain() {
  const queryClient = useQueryClient()
  return useApiMutation<StatusDomain>({
    fn: () => recheck(queryClient),
    invalidate: [],
  })
}

export function useStatusDomainDns() {
  const queryClient = useQueryClient()
  return useApiMutation<
    StatusDnsResult,
    { confirm: boolean; replace: boolean }
  >({
    fn: (body) => call<StatusDnsResult>(`${PATH}/dns`, post(body)),
    invalidate: [],
    onSuccess: (_, body) => {
      if (!body.confirm) return undefined
      // A rate limited refresh falls back to the cached answer.
      return recheck(queryClient).catch(() =>
        queryClient.invalidateQueries({ queryKey: statusDomainKey }),
      )
    },
  })
}

export function useRenewStatusCert() {
  return useApiMutation<unknown>({
    fn: () => call<unknown>(`${PATH}/cert/renew`, post({})),
    invalidate: [statusDomainKey],
  })
}

// ref: 3dc485edf5d3
