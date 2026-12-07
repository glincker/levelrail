// GET/PUT/DELETE /api/v1/settings/cloudflare-tunnel
// (internal/api/cloudflare_tunnel.go's cloudflareTunnelResource),
// following the same shape queries/emailSettings.ts already establishes
// for a single platform-wide settings row.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const cloudflareTunnelKeys = {
  all: ['cloudflare-tunnel'] as const,
  logs: ['cloudflare-tunnel', 'logs'] as const,
}

const CONNECTING_POLL_MS =
  Number(import.meta.env.VITE_CLOUDFLARE_TUNNEL_CONNECTING_POLL_MS) || 3000
const STEADY_POLL_MS =
  Number(import.meta.env.VITE_CLOUDFLARE_TUNNEL_POLL_MS) || 15000

// CloudflareTunnelSettings mirrors cloudflareTunnelResource exactly. The
// token itself never appears here: it's write-only on the request side
// (see UpdateCloudflareTunnelRequest), has_token reports presence
// instead.
export interface CloudflareTunnelSettings {
  enabled: boolean
  has_token: boolean
  status: 'connected' | 'connecting' | 'degraded' | 'disconnected' | 'error'
  message?: string
  network?: string
  // Set only while degraded.
  subnet?: string
  commands?: string[]
}

export type TunnelState =
  'connected' | 'connecting' | 'degraded' | 'error' | 'off'

// The status comes from reconcile conditions, which lag a save by one pass.
export function tunnelState(
  settings: Pick<CloudflareTunnelSettings, 'enabled' | 'status'>,
): TunnelState {
  if (!settings.enabled) return 'off'
  return settings.status === 'disconnected' ? 'connecting' : settings.status
}

export function tunnelPollInterval(
  settings: CloudflareTunnelSettings | undefined,
): number | false {
  if (!settings || tunnelState(settings) === 'off') return false
  return tunnelState(settings) === 'connecting'
    ? CONNECTING_POLL_MS
    : STEADY_POLL_MS
}

export interface CloudflareTunnelLogs {
  available: boolean
  logs: string
}

export async function fetchCloudflareTunnelLogs(): Promise<CloudflareTunnelLogs> {
  const res = await fetch('/api/v1/settings/cloudflare-tunnel/logs')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch cloudflare tunnel logs failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as CloudflareTunnelLogs
}

export function useCloudflareTunnelLogs(enabled: boolean) {
  return useQuery({
    queryKey: cloudflareTunnelKeys.logs,
    queryFn: fetchCloudflareTunnelLogs,
    enabled,
    retry: false,
    gcTime: 0,
  })
}

export interface UpdateCloudflareTunnelRequest {
  enabled: boolean
  // Empty/omitted means "leave the currently stored token unchanged".
  token?: string
}

export async function fetchCloudflareTunnelSettings(): Promise<CloudflareTunnelSettings> {
  const res = await fetch('/api/v1/settings/cloudflare-tunnel')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch cloudflare tunnel settings failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as CloudflareTunnelSettings
}

export function cloudflareTunnelSettingsQueryOptions() {
  return queryOptions({
    queryKey: cloudflareTunnelKeys.all,
    queryFn: fetchCloudflareTunnelSettings,
    staleTime: 60_000,
  })
}

export function useCloudflareTunnelSettings() {
  return useSuspenseQuery({
    ...cloudflareTunnelSettingsQueryOptions(),
    refetchInterval: (query) => tunnelPollInterval(query.state.data),
  })
}

// Non-suspending variant for callers that want to read tunnel status as
// a supplementary signal (AppOverviewHero's setup checklist) without
// making an unrelated page's whole Suspense boundary wait on it, the
// same reasoning queries/domainCheck.ts's useDomainCheck already uses
// plain useQuery instead of useSuspenseQuery for a similarly optional
// guidance signal. Shares the same query key/cache as
// useCloudflareTunnelSettings, so a tab that already visited
// /settings/cloudflare-tunnel reads this instantly with no extra
// request.
export function useCloudflareTunnelStatus(enabled: boolean) {
  return useQuery({ ...cloudflareTunnelSettingsQueryOptions(), enabled })
}

// 501 means the control plane was started without APP_MASTER_KEY, the
// same server-configuration-gap case queries/emailSettings.ts's
// updateEmailSettings carries for the identical reason (both route
// through internal/secrets).
export async function updateCloudflareTunnelSettings(
  req: UpdateCloudflareTunnelRequest,
): Promise<CloudflareTunnelSettings> {
  const res = await fetch('/api/v1/settings/cloudflare-tunnel', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (res.status === 501) {
    throw new ApiError(
      501,
      'Cloudflare Tunnel requires a master key to be configured on this control plane.',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `update cloudflare tunnel settings failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as CloudflareTunnelSettings
}

export function useUpdateCloudflareTunnelSettings() {
  const queryClient = useQueryClient()
  return useMutation<
    CloudflareTunnelSettings,
    ApiError,
    UpdateCloudflareTunnelRequest
  >({
    mutationFn: updateCloudflareTunnelSettings,
    onSuccess: (updated) => {
      queryClient.setQueryData(cloudflareTunnelKeys.all, updated)
    },
  })
}

// DELETE /api/v1/settings/cloudflare-tunnel: disables the tunnel and
// clears the stored token in one step (handleDisconnectCloudflareTunnel's
// own doc comment). Returns the resulting resource, not 204: the UI
// reflects the cleared state immediately without a refetch.
export async function disconnectCloudflareTunnel(): Promise<CloudflareTunnelSettings> {
  const res = await fetch('/api/v1/settings/cloudflare-tunnel', {
    method: 'DELETE',
  })
  if (res.status === 501) {
    throw new ApiError(
      501,
      'Cloudflare Tunnel requires a master key to be configured on this control plane.',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `disconnect cloudflare tunnel failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as CloudflareTunnelSettings
}

export function useDisconnectCloudflareTunnel() {
  const queryClient = useQueryClient()
  return useMutation<CloudflareTunnelSettings, ApiError, void>({
    mutationFn: disconnectCloudflareTunnel,
    onSuccess: (updated) => {
      queryClient.setQueryData(cloudflareTunnelKeys.all, updated)
    },
  })
}
