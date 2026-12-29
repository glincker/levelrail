import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { DEDUPE_STALE_MS } from '../lib/queryStale'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type TailscaleState =
  'connected' | 'connecting' | 'degraded' | 'error' | 'disconnected'

export interface TailscaleNode {
  tailnet: string
  name: string
  url?: string
  addresses: string[]
  expires_at?: string
  expires_soon: boolean
}

export interface TailscaleServe {
  target: 'dashboard' | 'app'
  app?: string
  port: number
  url?: string
  public: boolean
  warnings?: string[]
}

export interface TailscaleGuide {
  target: 'dashboard' | 'app'
  app?: string
  url?: string
  command: string
  undo: string
}

// Matches internal/api's tailscaleResource. The key is write only.
export interface TailscaleStatus {
  mode: 'container' | 'host' | 'off'
  enabled: boolean
  key_saved: boolean
  hostname?: string
  tags: string[]
  status: TailscaleState
  problem?: string
  message?: string
  commands?: string[]
  node?: TailscaleNode
  serves: TailscaleServe[]
  dashboard_blocked?: string
  host: { detected: boolean; node?: TailscaleNode; guide: TailscaleGuide[] }
}

export interface TailscaleUpdate {
  enabled?: boolean
  auth_key?: string
  hostname?: string
  tags?: string[]
}

export interface TailscaleServeInput {
  target: 'dashboard' | 'app'
  app?: string
  public?: boolean
  confirm_public?: boolean
}

export const tailscaleKeys = { all: ['tailscale'] as const }

const BASE = '/api/v1/settings/tailscale'

async function request(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<TailscaleStatus> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as TailscaleStatus
}

function put(url: string, what: string, body: unknown) {
  return request(url, what, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function tailscaleQueryOptions() {
  return queryOptions({
    queryKey: tailscaleKeys.all,
    queryFn: ({ signal }) =>
      request(BASE, 'fetch tailscale', { signal: readSignal(signal) }),
    staleTime: DEDUPE_STALE_MS,
  })
}

export function useTailscale() {
  return useSuspenseQuery({
    ...tailscaleQueryOptions(),
    refetchInterval: (query) =>
      query.state.data?.status === 'connecting' ? DEDUPE_STALE_MS : false,
  })
}

export function useUpdateTailscale() {
  return useApiMutation<TailscaleStatus, TailscaleUpdate>({
    meta: { errorToast: false },
    // The variables can hold an auth key, so they must not outlive the form.
    gcTime: 0,
    fn: (body) => put(BASE, 'update tailscale', body),
    invalidate: [tailscaleKeys.all],
  })
}

export function useDisconnectTailscale() {
  return useApiMutation<TailscaleStatus>({
    meta: { errorToast: false },
    fn: () => request(BASE, 'disconnect tailscale', { method: 'DELETE' }),
    invalidate: [tailscaleKeys.all],
  })
}

export function useTailscaleServe() {
  return useApiMutation<TailscaleStatus, TailscaleServeInput>({
    meta: { errorToast: false },
    fn: (body) => put(`${BASE}/serve`, 'serve over tailscale', body),
    invalidate: [tailscaleKeys.all],
  })
}

export function useTailscaleUnserve() {
  return useApiMutation<TailscaleStatus, string>({
    meta: { errorToast: false },
    fn: (app) =>
      request(
        app ? `${BASE}/serve?app=${encodeURIComponent(app)}` : `${BASE}/serve`,
        'stop serving',
        { method: 'DELETE' },
      ),
    invalidate: [tailscaleKeys.all],
  })
}
