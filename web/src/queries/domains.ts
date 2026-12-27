// Query-key factories and fetchers for the centralized Domains page:
// GET /api/v1/domains (internal/api/ingress_settings.go's
// handleListDomains, every service_domains row) and GET/PUT
// /api/v1/settings/ingress (handleGetIngressSettings/
// handleUpdateIngressSettings, the platform-wide ACME toggle and
// primary-domain setting). Two distinct resources sharing one file since
// they're consumed by the same route and nowhere else, the same
// "one file per route's own data needs" shape queries/certificates.ts
// already keeps separate from queries/apps.ts despite both feeding
// settings/general.tsx.

import { inlineErrorMeta, type InlineErrorOptions } from '@/lib/inlineError'
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  AcmeFailure,
  DomainCheckStatus,
  DomainResolver,
  ProxyCertificate,
  TlsOwner,
} from './domainCheck'
import type { ReachMode } from './domainReach'
import type { DomainEnforcement } from '../lib/domainEnforcement'
import {
  META_HEADER,
  parseMetaHeader,
  setCloudflareMeta,
  sourceParam,
  type SourceFields,
  type SourceFilter,
} from '../lib/cloudflareSource'

export const domainKeys = {
  all: ['domains'] as const,
}

// Domain mirrors internal/api/ingress_settings.go's domainResource wire
// shape exactly. The four flags are read-only status visibility: this
// page never writes them, see DomainRow.tsx's own doc comment for why.
export interface Domain extends SourceFields {
  domain: string
  // Name of the stack managing this domain, absent when none.
  managed_by_stack?: string
  service_name: string
  waf_enabled: boolean
  has_redirect: boolean
  maintenance_enabled: boolean
  has_basic_auth: boolean
  // automatic marks a generated <app>.<dashed-ip>.sslip.io hostname.
  automatic?: boolean
  // acme_failure is the CA's last error for this hostname, if any.
  acme_failure?: AcmeFailure
  // tls_owner says who terminates TLS; proxy_certificate is what a managing
  // proxy serves, when known.
  tls_owner?: TlsOwner
  proxy_certificate?: ProxyCertificate
  reach_mode?: ReachMode
  reach_source?: 'detected' | 'override'
  reach_reason?: string
  reach_suggestion?: ReachMode
  // kind is standalone for a domain not linked to any app; target is then
  // where it proxies and service_name is empty.
  kind?: 'app' | 'standalone' | 'cloudflare'
  target?: string
  // enforcement says which saved traffic controls visitors really get.
  enforcement?: DomainEnforcement
  // issues are the problems the last ingress pass found (dropped or downgraded).
  issues?: DomainIssue[]
  environment?: string
  environment_id?: string
  // The link a visitor can open now, or why there is none.
  reachable_url?: string
  reachable_reason?: 'stopped' | 'not_resolving' | 'not_routed' | 'held_back'
  // Negative once expired; absent when the domain has no certificate.
  tls_days_left?: number
  // fallback is true when the stored certificate is the untrusted local
  // fallback, not one from a public CA.
  fallback?: boolean
}

export interface DomainIssue {
  domain: string
  code: string
  severity: 'dropped' | 'degraded'
  message: string
}

export async function fetchDomains(
  source: SourceFilter = 'all',
): Promise<Domain[]> {
  const res = await fetch(`/api/v1/domains${sourceParam(source)}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch domains failed: ${res.status}`),
    )
  }
  const rows = ((await res.json()) as Domain[] | null) ?? []
  setCloudflareMeta(
    rows,
    parseMetaHeader(res.headers?.get(META_HEADER) ?? null),
  )
  return rows
}

// staleTime matches certificatesQueryOptions's own reasoning
// (queries/certificates.ts): a settings-style page visited occasionally
// doesn't need live tracking down to the second.
export function domainsQueryOptions(source: SourceFilter = 'all') {
  return queryOptions({
    queryKey:
      source === 'all' ? domainKeys.all : [...domainKeys.all, 'source', source],
    queryFn: () => fetchDomains(source),
    staleTime: 60_000,
    // The cloudflare meta rides on the array identity, so keep each fetch's own.
    structuralSharing: false,
  })
}

export function useDomains(source: SourceFilter = 'all') {
  return useSuspenseQuery(domainsQueryOptions(source))
}

export const ingressSettingsKeys = {
  all: ['ingress-settings'] as const,
}

// IngressSettings mirrors internal/api/ingress_settings.go's
// ingressSettingsResource wire shape exactly.
export interface IngressSettings {
  primary_domain?: string
  acme_enabled: boolean
  acme_email?: string
  // First admin's address, offered as a form default only.
  suggested_acme_email?: string
  acme_directory_url?: string
  hsts_enabled: boolean
  // Toggle for automatic <app>.<dashed-ip>.sslip.io hostnames.
  fallback_domains_enabled?: boolean
  // Read-only: the server address apps are reachable at and how it was found.
  public_host?: string
  public_host_source?: 'env' | 'detected' | 'disabled' | 'none'
  // Port clients use behind a proxy; 0 or omitted means the ingress listen port.
  public_https_port?: number
  // A proxy owns TLS: no ACME here. The two flags below are read-only.
  tls_terminated_upstream?: boolean
  acme_skipped_upstream?: boolean
  trusted_proxies_missing?: boolean
  // Set when real certificates are on but cannot work: the ingress does not
  // listen on 80 and 443 and there is no DNS-01 provider.
  acme_blocked?: 'non_standard_ports'
  ingress_http_port?: number
  ingress_https_port?: number
  // New apps without a domain get <app>.<base>, with the DNS record created.
  apps_base_domain?: string
  dns_cname_target?: string
  dns_ttl_seconds?: number
  dns_proxied?: boolean
}

export async function fetchIngressSettings(): Promise<IngressSettings> {
  const res = await fetch('/api/v1/settings/ingress')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch ingress settings failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as IngressSettings
}

export function ingressSettingsQueryOptions() {
  return queryOptions({
    queryKey: ingressSettingsKeys.all,
    queryFn: fetchIngressSettings,
    staleTime: 60_000,
  })
}

export function useIngressSettings() {
  return useSuspenseQuery(ingressSettingsQueryOptions())
}

// PUT /api/v1/settings/ingress (handleUpdateIngressSettings),
// AbilityRoot-gated on the backend: rejects acme_enabled without a
// syntactically valid acme_email with a 400, whose message
// readErrorMessage surfaces verbatim so the settings form can show the
// real server-side reason rather than a generic failure.
export async function updateIngressSettings(
  settings: IngressSettings,
): Promise<IngressSettings> {
  const res = await fetch('/api/v1/settings/ingress', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(settings),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `update ingress settings failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as IngressSettings
}

// On success, writes the server's response straight into the cache
// (the PUT response already is the new canonical state), the same
// pattern useUpdateApp (queries/apps.ts) already establishes, rather
// than invalidating and refetching.
export function useUpdateIngressSettings(opts?: InlineErrorOptions) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: inlineErrorMeta(opts),
    mutationFn: updateIngressSettings,
    onSuccess: (updated) => {
      queryClient.setQueryData(ingressSettingsKeys.all, updated)
    },
  })
}

export const ingressDomainCheckKeys = {
  all: ['ingress-settings', 'check'] as const,
}

// IngressDomainCheckResult mirrors GET /api/v1/settings/ingress/check's
// (internal/api/ingress_settings.go's handleCheckIngressDomain) wire
// shape exactly: domainCheckResponse's own fields plus configured,
// discriminated on it so a caller can't read Status/ExpectedHost without
// first narrowing past the "no primary domain set yet" case.
export type IngressDomainCheckResult =
  | { configured: false }
  | {
      configured: true
      domain: string
      expected_host?: string
      expected_ipv4?: string[]
      expected_ipv6?: string[]
      host_inferred?: boolean
      resolved: boolean
      resolved_hosts?: string[]
      stale_ipv6?: string[]
      status: DomainCheckStatus
      checked_at?: string
      resolvers?: DomainResolver[]
    }

export async function fetchIngressDomainCheck(): Promise<IngressDomainCheckResult> {
  const res = await fetch('/api/v1/settings/ingress/check?refresh=true')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `check ingress domain failed: ${res.status}`),
    )
  }
  return (await res.json()) as IngressDomainCheckResult
}

export function ingressDomainCheckQueryOptions() {
  return queryOptions({
    queryKey: ingressDomainCheckKeys.all,
    queryFn: fetchIngressDomainCheck,
  })
}

// Same bounded auto-poll restraint as queries/domainCheck.ts's
// useDomainCheck: keep polling only while the primary domain hasn't
// resolved to this control plane yet, capped so an idle open settings
// tab can't turn into an indefinite background DNS poll.
const UNRESOLVED_POLL_INTERVAL_MS = 5_000
const MAX_AUTO_POLL_ATTEMPTS = 24 // 24 * 5s = 2 minutes of automatic polling

export function useIngressDomainCheck() {
  return useQuery({
    ...ingressDomainCheckQueryOptions(),
    refetchInterval: (query) => {
      if (!query.state.data?.configured) return false
      if (query.state.data.status === 'connected') return false
      if (query.state.dataUpdateCount >= MAX_AUTO_POLL_ATTEMPTS) return false
      return UNRESOLVED_POLL_INTERVAL_MS
    },
  })
}
