// GET /api/v1/network/proxy/config: read-only Caddy routes and published ports.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface ProxyConfigRoute {
  domain: string
  app: string
  node_id: string
  node_name?: string
  upstream: string
  tls_status?: string
  tls_source?: string
  snippet: string
}

export interface ProxyConfigPort {
  app: string
  node_id: string
  node_name?: string
  kind: 'routed' | 'published'
  container_port: number
  host_port: number
  protocol: string
  bind: string
}

export interface ProxyConfig {
  routes: ProxyConfigRoute[]
  ports: ProxyConfigPort[]
}

export async function fetchProxyConfig(app: string): Promise<ProxyConfig> {
  const qs = app ? `?app=${encodeURIComponent(app)}` : ''
  const res = await fetch(`/api/v1/network/proxy/config${qs}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch proxy config failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProxyConfig
}

export function proxyConfigQueryOptions(app: string) {
  return queryOptions({
    queryKey: ['network-proxy-config', app] as const,
    queryFn: () => fetchProxyConfig(app),
  })
}

export function useProxyConfig(app: string) {
  return useQuery(proxyConfigQueryOptions(app))
}
