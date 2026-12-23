// Matches /api/v1/cloudflare/tunnels. Every wire shape of the Tunnels tab lives here.

import { useQuery } from '@tanstack/react-query'
import { pollMs } from '../lib/pollTier'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cloudflareTunnelKeys } from './cloudflareTunnel'
import { cfCache } from './cloudflareQueryOptions'

export type TunnelStatus = 'healthy' | 'degraded' | 'down' | 'inactive'

export interface TunnelConnector {
  id: string
  version: string
  origin_ip: string
  arch: string
  colo: string
  opened_at: string
}

export interface TunnelHostname {
  hostname: string
  service: string
  path?: string
  zone_id?: string
  dns_record_id?: string
  cname_ok?: boolean
}

export interface Tunnel {
  id: string
  name: string
  status: TunnelStatus
  created_at: string
  managed: boolean
  connectors: TunnelConnector[]
  hostnames: TunnelHostname[]
}

export interface TunnelRun {
  docker: string
  systemd: string
  levelrail: string
  shown_once?: boolean
}

export interface HostnameInput {
  hostname: string
  service: string
  path?: string
}

export interface HostnameDiff {
  op: 'add' | 'update' | 'remove'
  hostname: string
  service: string
}

export interface HostnamesPlan {
  plan: unknown
  diff: HostnameDiff[]
  critical: boolean
  step_up?: StepUpNeed
}

export interface DeletePlan {
  plan: unknown
  critical?: boolean
  cnames?: string[]
  step_up?: StepUpNeed
}

export const tunnelsKey = ['cloudflare', 'tunnels'] as const
const BASE = '/api/v1/cloudflare/tunnels'
const one = (id: string) => `${BASE}/${encodeURIComponent(id)}`

export const isTunnelsUnavailable = isCfUnavailable
export const isTunnelNotManaged = (e: unknown) => hasCode(e, 'not_managed')
export const hasConnectors = (e: unknown) => hasCode(e, 'tunnel_has_connectors')
export const isDnsConflictError = (e: unknown) => hasCode(e, 'dns_conflict')

export function useTunnels() {
  return useQuery({
    ...cfCache('slow'),
    queryKey: tunnelsKey,
    queryFn: ({ signal }) =>
      cfRequest<{ tunnels: Tunnel[] }>(BASE, {
        signal,
        fallbackMessage: 'Could not load tunnels',
      }),
    retry: false,
  })
}

export interface TunnelLive {
  status: TunnelStatus
  connectors: TunnelConnector[]
  checked_at: string
}

// Polls only while the card is mounted and the page is visible.
export function useTunnelStatus(id: string) {
  return useQuery({
    queryKey: [...tunnelsKey, id, 'status'],
    queryFn: ({ signal }) =>
      cfRequest<TunnelLive>(`${one(id)}/status`, {
        signal,
        fallbackMessage: 'Could not read tunnel status',
      }),
    refetchInterval: pollMs('steady'),
    refetchIntervalInBackground: false,
    retry: false,
  })
}

export interface CreateTunnelResult {
  tunnel: Tunnel
  run: TunnelRun
}

export function useCreateTunnel() {
  return useApiMutation<CreateTunnelResult, { name: string }>({
    meta: { errorToast: false },
    fn: ({ name }) =>
      cfRequest<CreateTunnelResult>(BASE, {
        method: 'POST',
        body: { name },
        fallbackMessage: 'Could not create the tunnel',
      }),
    invalidate: () => [tunnelsKey],
    // The one-time token must not linger in the mutation cache.
    gcTime: 0,
  })
}

export function useTunnelRun() {
  return useApiMutation<{ run: TunnelRun }, { id: string }>({
    meta: { errorToast: false },
    fn: ({ id }) =>
      cfRequest<{ run: TunnelRun }>(`${one(id)}/run`, {
        fallbackMessage: 'Could not read the run command',
      }),
    invalidate: () => [],
    gcTime: 0,
  })
}

export const isConnectorInUse = (e: unknown) => hasCode(e, 'connector_in_use')

export function useRunTunnelHere() {
  return useApiMutation<
    { tunnel_id: string; enabled: boolean },
    { id: string; replace: boolean }
  >({
    meta: { errorToast: false },
    fn: ({ id, replace }) =>
      cfRequest('/api/v1/cloudflare/local-connector', {
        method: 'PUT',
        body: { tunnel_id: id, replace },
        fallbackMessage: 'Could not start the tunnel on this server',
      }),
    invalidate: () => [tunnelsKey, cloudflareTunnelKeys.all],
  })
}

export function previewDeleteTunnel(
  id: string,
  force: boolean,
): Promise<DeletePlan> {
  return cfRequest<DeletePlan>(
    `${one(id)}?dry_run=true${force ? '&force=true' : ''}`,
    { method: 'DELETE', fallbackMessage: 'Could not preview the delete' },
  )
}

export function useDeleteTunnel() {
  return useApiMutation<
    { id: string; deleted: boolean; removed_cnames: string[] },
    { id: string; force: boolean }
  >({
    meta: { errorToast: false },
    fn: ({ id, force }) =>
      cfRequest(`${one(id)}${force ? '?force=true' : ''}`, {
        method: 'DELETE',
        fallbackMessage: 'Could not delete the tunnel',
      }),
    invalidate: () => [tunnelsKey],
  })
}

export interface HostnamesVars {
  id: string
  hostnames: HostnameInput[]
  auto_cname: boolean
  dry_run: boolean
}

export function useSaveHostnames() {
  return useApiMutation<HostnamesPlan | { tunnel: Tunnel }, HostnamesVars>({
    meta: { errorToast: false },
    fn: ({ id, ...body }) =>
      cfRequest(`${one(id)}/hostnames`, {
        method: 'PUT',
        body,
        fallbackMessage: 'Could not save the hostnames',
      }),
    invalidate: (v) => (v.dry_run ? [] : [tunnelsKey]),
  })
}

// ref: cd02b18bac1c
