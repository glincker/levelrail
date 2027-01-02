// GET /api/v1/system/proxy-integration and its setup/apply/verify actions:
// make a domain live behind an existing reverse proxy (Traefik, nginx, Caddy).
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'
import { findProxyDomain, nextPollInterval } from '../lib/proxyIntegration'

export type ProxyKind = 'traefik' | 'nginx' | 'caddy' | 'haproxy' | 'none'
export type ProxyProviderKind =
  'embedded' | 'traefik' | 'nginx' | 'caddy' | 'haproxy'
export type ProxyProviderMode = 'builtin' | 'managed' | 'manual'
export type ProxyStepId =
  'detect' | 'tls_upstream' | 'routes' | 'dns' | 'verify'
export type ProxyStepState = 'done' | 'todo' | 'blocked' | 'error'
export type ProxyRouteState = 'missing' | 'written' | 'stale' | 'error'

export interface DetectedProxy {
  kind: ProxyKind
  container: string
  image: string
  published_ports: number[]
  dynamic_dir: string
  entrypoint_http: string
  entrypoint_https: string
  cert_resolver: string
  upstream_host: string
  cert_dir?: string
  webroot?: string
  complete: boolean
  missing: string[]
}

export interface ProxySettings {
  integration: 'off' | 'traefik_file' | 'nginx_file'
  dynamic_dir: string
  entrypoint_http: string
  entrypoint_https: string
  cert_resolver: string
  upstream_host: string
  container?: string
  cert_dir?: string
  webroot?: string
}

export interface ProxyProvider {
  kind: ProxyProviderKind
  mode: ProxyProviderMode
  detected: boolean
  selected: boolean
}

export interface ProxyIngress {
  http_port: number
  https_port: number
  dashboard_addr: string
  tls_terminated_upstream: boolean
  public_https_port: number
}

export interface ProxyCertificate {
  issuer: string
  not_after: string
  valid: boolean
  trusted?: boolean
  expired?: boolean
  class?: string
}

export interface ProxyDomain {
  domain: string
  target: 'app' | 'dashboard'
  app: string
  file: string
  state: ProxyRouteState
  proxy_loaded: boolean | null
  reachable: boolean
  certificate: ProxyCertificate | null
  last_error: string
  checked_at: string
  // delivered: verification proved requests reach the built-in ingress.
  delivered?: boolean
  // Diagnosis code, hint, snippet and evidence explain an unusable certificate.
  diagnosis?: string
  hint?: string
  snippet?: string
  evidence?: string[]
  // Set while a certificate is still expected: poll until then.
  recheck_until?: string
  first_seen?: string
}

export interface ProxyStep {
  id: ProxyStepId
  state: ProxyStepState
  detail: string
}

// A hand configured proxy that last passed a check.
export interface ProxyInUse {
  provider: ProxyProviderKind
  address: string
  checked_at: string
}

export interface ProxyCheckRequest {
  provider: ProxyProviderKind
  address: string
}

export interface ProxyCheckResult {
  ok: boolean
  code?: string
  message: string
  warning?: string
}

export interface ProxyIntegration {
  detected: DetectedProxy
  settings: ProxySettings
  ingress: ProxyIngress
  domains: ProxyDomain[]
  steps: ProxyStep[]
  provider?: ProxyProviderKind
  providers?: ProxyProvider[]
  in_use?: ProxyInUse
}

export interface ProxySetupRequest {
  confirm: boolean
  dynamic_dir?: string
  provider?: ProxyProviderKind | 'auto'
  cert_dir?: string
}

// Setup answers with the integration plus what it did or would do. A
// manual provider (Caddy, HAProxy) returns a snippet and never applies.
export interface ProxySetupResult extends ProxyIntegration {
  dry_run?: boolean
  changes?: string[]
  manual?: boolean
  snippet?: string
}

export const proxyIntegrationKeys = {
  all: ['system', 'proxy-integration'] as const,
}

const BASE = '/api/v1/system/proxy-integration'

async function readJson<T>(res: Response, action: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${action} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

// 404 and 501 mean this server version has no proxy integration: null, not an error.
export async function fetchProxyIntegration(
  signal?: AbortSignal,
): Promise<ProxyIntegration | null> {
  const res = await fetch(BASE, { signal: readSignal(signal) })
  if (res.status === 404 || res.status === 501) return null
  return readJson<ProxyIntegration>(res, 'proxy integration')
}

export function proxyIntegrationQueryOptions() {
  return queryOptions({
    queryKey: proxyIntegrationKeys.all,
    queryFn: ({ signal }) => fetchProxyIntegration(signal),
    staleTime: 5_000,
    retry: false,
  })
}

// Polls only while a domain is not live, and at most MAX_POLLS times. The
// budget counts finished fetches: refetchInterval runs far more often than that.
export function useProxyIntegration() {
  const queryClient = useQueryClient()
  const fetchCount = () => {
    const state = queryClient.getQueryState(proxyIntegrationKeys.all)
    return (state?.dataUpdateCount ?? 0) + (state?.errorUpdateCount ?? 0)
  }
  const [mountedAt] = useState(fetchCount)
  const baseline = useRef(mountedAt)
  const query = useQuery({
    ...proxyIntegrationQueryOptions(),
    refetchInterval: (q) => {
      const fetches = q.state.dataUpdateCount + q.state.errorUpdateCount
      // The first load is not a poll.
      return nextPollInterval(q.state.data, fetches - baseline.current - 1)
    },
  })
  return {
    ...query,
    restartPolling: () => {
      baseline.current = fetchCount()
    },
  }
}

async function send<T>(
  method: 'POST' | 'PUT',
  path: string,
  body?: unknown,
  action = 'proxy integration',
): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  return readJson<T>(res, action)
}

// Verify answers with the whole integration. No domain verifies every route.
export function verifyProxyRoutes(
  domain?: string,
  retry = false,
): Promise<ProxyIntegration> {
  const query = domain
    ? `?domain=${encodeURIComponent(domain)}${retry ? '&retry=1' : ''}`
    : ''
  return send('POST', `${BASE}/verify${query}`)
}

async function verifyDomain(
  domain: string,
  retry = false,
): Promise<ProxyDomain> {
  const row = findProxyDomain(await verifyProxyRoutes(domain, retry), domain)
  if (!row) throw new ApiError(404, `${domain} is not routed by this instance`)
  return row
}

function useInvalidating<V, R>(fn: (vars: V) => Promise<R>) {
  const queryClient = useQueryClient()
  return useMutation<R, ApiError, V>({
    mutationFn: fn,
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: proxyIntegrationKeys.all })
    },
  })
}

export function useSetupProxyIntegration() {
  return useInvalidating<ProxySetupRequest, ProxySetupResult>((req) =>
    send('POST', `${BASE}/setup`, req),
  )
}

// Partial update: the server keeps every ingress field that is not sent.
export function useTrustProxyTLS() {
  return useInvalidating<void, unknown>(() =>
    send(
      'PUT',
      '/api/v1/settings/ingress',
      { tls_terminated_upstream: true },
      'update ingress settings',
    ),
  )
}

export function useApplyProxyIntegration() {
  return useInvalidating<void, ProxyIntegration>(() =>
    send('POST', `${BASE}/apply`),
  )
}

// Sends one request through the user's own proxy; a pass saves it as in use.
export function useCheckProxy() {
  return useInvalidating<ProxyCheckRequest, ProxyCheckResult>((req) =>
    send('POST', `${BASE}/check`, req, 'proxy check'),
  )
}

export function useVerifyProxyDomain() {
  return useInvalidating<string, ProxyDomain>((domain) => verifyDomain(domain))
}

// Makes the proxy re-attempt a failed certificate request, then verifies.
export function useRetryProxyCert() {
  return useInvalidating<string, ProxyDomain>((domain) =>
    verifyDomain(domain, true),
  )
}

export function useUpdateProxySettings() {
  return useInvalidating<ProxySettings, ProxySettings>((settings) =>
    send(
      'PUT',
      '/api/v1/settings/proxy-integration',
      settings,
      'save proxy settings',
    ),
  )
}
