// Query-key factory and fetcher for GET
// /api/v1/apps/{name}/domains/{domain}/check
// (internal/api/domain_check.go's handleCheckDomain): the guidance layer
// on top of domain connection, so an operator who doesn't already know
// what an A record is can see the exact DNS record to add and watch it
// flip to "connected" once it actually resolves.

import { queryOptions, useQuery, type QueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'
import { createLimiter } from '../lib/limitConcurrency'

// A domain list mounts one check per row. "Check now" stays unqueued.
const limitDomainCheck = createLimiter(4)

export type DomainCheckStatus =
  | 'connected'
  | 'propagating'
  | 'not_resolving'
  | 'resolves_elsewhere'
  | 'unconfigured'

// What one resolver answered, so a check can say why it reads the way it does.
export interface DomainResolver {
  name: string
  addresses?: string[]
  error?: string
}

// One resolver's answer; authoritative answers are the source of truth.
export interface DnsSource {
  name: string
  addresses?: string[]
  ttl?: number
  error?: string
}

export type DnsVerdict =
  'dns_ready' | 'public_ready' | 'not_found' | 'points_elsewhere' | 'unknown'

export interface DnsHint {
  code: string
  message: string
}

export type AcmeAction =
  | 'open_port_80'
  | 'fix_dns'
  | 'wait_rate_limit'
  | 'fix_caa'
  | 'other_proxy'
  | 'check_logs'

// Mirrors internal/api's acmeFailureResource: the CA's last error for a
// hostname, classified into one concrete next step.
export interface AcmeFailure {
  error: string
  renewal: boolean
  at: string
  reason: string
  action: AcmeAction
}

// Who runs the zone's name servers, as detected by the control plane.
export type NameserverProvider =
  | 'cloudflare'
  | 'route53'
  | 'digitalocean'
  | 'hetzner'
  | 'namecheap'
  | 'godaddy'
  | 'porkbun'
  | 'google'
  | 'azure'
  | 'ns1'
  | 'desec'
  | 'other'
  | 'unknown'

export type DnsProvider = 'cloudflare' | 'route53' | 'googleclouddns' | 'none'

// Who terminates TLS for a hostname (internal/tlsowner).
export type TlsOwner = 'acme' | 'internal' | 'proxy' | 'custom' | 'tunnel'

// The certificate a managing proxy serves, as last verified.
export interface ProxyCertificate {
  issuer?: string
  not_after: string
  status: 'healthy' | 'expiring_soon' | 'expired'
}

// The HTTP status the domain's route answered on its last stored probe.
export interface DomainRouteStatus {
  status: number
  ok: boolean
  checked_at: string
}

// Mirrors internal/api/domain_check.go's domainCheckResponse wire shape
// exactly.
export interface DomainCheckResult {
  domain: string
  expected_host?: string
  expected_ipv4?: string[]
  expected_ipv6?: string[]
  host_inferred?: boolean
  resolved: boolean
  resolved_hosts?: string[]
  /** AAAA answers pointing elsewhere while IPv4 is correct. */
  stale_ipv6?: string[]
  status: DomainCheckStatus
  expected_private?: boolean
  challenge?: 'http-01' | 'dns-01-required' | 'upstream-proxy'
  dns_provider?: DnsProvider
  acme_failure?: AcmeFailure
  tls_owner?: TlsOwner
  proxy_certificate?: ProxyCertificate
  checked_at?: string
  resolvers?: DomainResolver[]
  authoritative?: DnsSource[]
  public?: DnsSource[]
  local?: DnsSource[]
  verdict?: DnsVerdict
  local_stale?: boolean
  retry_at?: string
  escalated?: boolean
  flush_command?: string
  hints?: DnsHint[]
  zone?: string
  nameserver_provider?: NameserverProvider
  route?: DomainRouteStatus
}

export const domainCheckKeys = {
  detail: (appName: string, domain: string) =>
    ['apps', appName, 'domains', domain, 'check'] as const,
}

export async function fetchDomainCheck(
  appName: string,
  domain: string,
  // Only a button press skips the server's cached answer: a page load never does.
  refresh = false,
  signal?: AbortSignal,
): Promise<DomainCheckResult> {
  // A row with no app uses the app independent read, never an empty segment.
  const url = appName
    ? `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}/check`
    : `/api/v1/domains/${encodeURIComponent(domain)}/dns-check`
  const res = await fetch(refresh ? `${url}?refresh=true` : url, {
    signal: readSignal(signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `check domain failed: ${res.status}`),
    )
  }
  return (await res.json()) as DomainCheckResult
}

// Polled only while the domain hasn't resolved to this control plane
// yet, the same "poll while the outcome is still in flight, then go
// idle" restraint queries/backupHistory.ts's useBackupHistory already
// applies to a different in-flight-outcome problem. DNS propagation can
// realistically take minutes to hours (unlike a database dump, which
// finishes in seconds), so unlike that precedent this auto-poll is also
// capped at MAX_AUTO_POLL_ATTEMPTS: past that, DomainDnsCheck's own
// "Check now" button is how an operator resumes checking, not a silent
// background poll running for the rest of the tab's lifetime.
const UNRESOLVED_POLL_INTERVAL_MS = 5_000
const MAX_AUTO_POLL_ATTEMPTS = 24 // 24 * 5s = 2 minutes at the fast rate
// After the fast rate the poll backs off instead of stopping, so a slow
// record still turns green without the operator pressing anything.
const BACKOFF_START_MS = 15_000
const BACKOFF_MAX_MS = 300_000

export function pollIntervalMs(updateCount: number): number {
  if (updateCount < MAX_AUTO_POLL_ATTEMPTS) return UNRESOLVED_POLL_INTERVAL_MS
  const steps = updateCount - MAX_AUTO_POLL_ATTEMPTS
  return Math.min(BACKOFF_START_MS * 2 ** Math.min(steps, 8), BACKOFF_MAX_MS)
}

export function domainCheckQueryOptions(appName: string, domain: string) {
  return queryOptions({
    queryKey: domainCheckKeys.detail(appName, domain),
    queryFn: ({ signal }) =>
      limitDomainCheck(
        () => fetchDomainCheck(appName, domain, undefined, signal),
        signal,
      ),
    enabled: domain.length > 0,
  })
}

// The "check now" path: a fresh lookup written into the same cache entry. A
// failure lands in the query's error state, so callers have nothing to catch.
export async function recheckDomain(
  client: QueryClient,
  appName: string,
  domain: string,
): Promise<void> {
  await client.prefetchQuery({
    queryKey: domainCheckKeys.detail(appName, domain),
    queryFn: ({ signal }) => fetchDomainCheck(appName, domain, true, signal),
    staleTime: 0,
  })
}

// poll: false hands rechecking to the readiness countdown once a result
// exists, so two timers never restart each other.
export function useDomainCheck(
  appName: string,
  domain: string,
  options: { poll?: boolean } = {},
) {
  const poll = options.poll ?? true
  return useQuery({
    ...domainCheckQueryOptions(appName, domain),
    refetchInterval: (query) => {
      if (query.state.data?.status === 'connected') return false
      if (!poll && query.state.data) return false
      return pollIntervalMs(query.state.dataUpdateCount)
    },
  })
}
