// Matches internal/api/app_urls.go: every way to reach one app right now.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollUnlessMissing } from '../lib/pollUnlessMissing'

export type AppUrlKind = 'loopback' | 'lan' | 'public' | 'domain' | 'internal'

export type ReachableHint =
  'reachable' | 'not_running' | 'bound_localhost' | 'remote_node' | 'unknown'

export type AddressVia =
  | 'custom_domain'
  | 'apps_domain'
  | 'auto_dns'
  | 'lan_name'
  | 'lan_domain'
  | 'tailnet'
  | 'ip'
  | 'localhost'

export type NextAction =
  | 'set_apps_domain'
  | 'open_on_network'
  | 'publish_tunnel'
  | 'add_domain'
  | 'start_app'
  | 'turn_on_names'

export interface AppUrlAddress {
  kind: AppUrlKind
  host?: string
  url?: string
  port?: number
  reachable_hint: ReachableHint
  via?: AddressVia
}

export interface AppUrls {
  app: string
  container_port: number
  host_port?: number
  bind_address: string
  running: boolean
  node?: string
  local_node: boolean
  addresses: AppUrlAddress[]
  http_fallback_url?: string
  next_action?: NextAction
}

export const appUrlsKeys = {
  detail: (app: string) => ['apps', app, 'urls'] as const,
}

export function fetchAppUrls(
  app: string,
  signal?: AbortSignal,
): Promise<AppUrls> {
  return apiRequest<AppUrls>(`/api/v1/apps/${encodeURIComponent(app)}/urls`, {
    fallbackMessage: 'fetch app urls failed',
    signal,
  })
}

export function appUrlsQueryOptions(app: string) {
  return queryOptions({
    queryKey: appUrlsKeys.detail(app),
    queryFn: ({ signal }) => fetchAppUrls(app, signal),
  })
}

export function useAppUrls(app: string) {
  return useQuery({
    ...appUrlsQueryOptions(app),
    refetchInterval: pollUnlessMissing(30_000),
  })
}
