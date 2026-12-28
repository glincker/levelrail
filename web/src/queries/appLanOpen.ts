// Matches internal/api/app_lan_open.go: the temporary private-network opening.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface AppLanOpen {
  app: string
  active: boolean
  available: boolean
  blocked?: string
  reason?: string
  url?: string
  address?: string
  host_port?: number
  expires_at?: string
  ready: boolean
  recreates: boolean
  changes: { kind: string; from?: string; to?: string }[]
  warnings?: string[]
  unrestricted?: boolean
  nat_reason?: string
  default_seconds: number
  max_seconds: number
}

const RESTART_POLL_MS = 3000
const OPEN_POLL_MS = 15000

const key = (app: string) => ['apps', app, 'open-network'] as const

function call(
  app: string,
  method: 'GET' | 'POST' | 'DELETE',
  body?: object,
  signal?: AbortSignal,
) {
  return apiRequest<AppLanOpen>(
    `/api/v1/apps/${encodeURIComponent(app)}/open-network`,
    { method, body, fallbackMessage: 'open on network', signal },
  )
}

export function useAppLanOpen(app: string, enabled: boolean) {
  return useQuery({
    queryKey: key(app),
    queryFn: ({ signal }) => call(app, 'GET', undefined, signal),
    enabled,
    retry: false,
    refetchInterval: (q) => {
      if (!q.state.data?.active) return false
      return q.state.data.ready ? OPEN_POLL_MS : RESTART_POLL_MS
    },
  })
}

export type LanOpenAction =
  'close' | { seconds: number; allowUnrestricted?: boolean }

export function useSetAppLanOpen(app: string) {
  const qc = useQueryClient()
  return useApiMutation({
    fn: (action: LanOpenAction) =>
      action === 'close'
        ? call(app, 'DELETE')
        : call(app, 'POST', {
            for: `${String(action.seconds)}s`,
            allow_unrestricted: action.allowUnrestricted,
          }),
    invalidate: [['apps', app]],
    onSuccess: (data) => {
      qc.setQueryData(key(app), data)
    },
  })
}

// ref: d2c50e64527c
