// GET /api/v1/network/proxy/config: read-only Caddy routes and published ports.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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

export async function fetchProxyConfig(
  app: string,
  signal?: AbortSignal,
): Promise<ProxyConfig> {
  const qs = app ? `?app=${encodeURIComponent(app)}` : ''
  return apiRequest<ProxyConfig>(`/api/v1/network/proxy/config${qs}`, {
    fallbackMessage: 'fetch proxy config failed',
    signal,
  })
}

export function proxyConfigQueryOptions(app: string) {
  return queryOptions({
    queryKey: ['network-proxy-config', app] as const,
    queryFn: ({ signal }) => fetchProxyConfig(app, signal),
  })
}

export function useProxyConfig(app: string) {
  return useQuery(proxyConfigQueryOptions(app))
}
