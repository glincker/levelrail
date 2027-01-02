// Server migration hub (internal/api/migration_hub*.go). The source password
// only travels in the create and apply request bodies, never the query cache.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import type { CopyTable } from './migration'
import { apiRequest } from '@/lib/apiRequest'

// Poll cadence while a run is in flight; settled state stops polling.
const POLL_2000_MS = 2000

export type HubStep = 'inventory' | 'preflight' | 'copy' | 'verify' | 'cutover'
export type HubItemStatus = 'pending' | 'copying' | 'verified' | 'failed'
export type HubSeverity = 'ok' | 'warn' | 'block'

export interface HubCheck {
  id: string
  severity: HubSeverity
  message: string
  next_action?: string
}

export interface HubPreflight {
  checks: HubCheck[]
  target_version: string
  required_bytes: number
  estimate_seconds: number
  blocked: boolean
}

export interface HubItem {
  source_db: string
  size_bytes: number
  tables: number
  extensions?: string[]
  target_name: string
  target_version: string
  selected: boolean
  status: HubItemStatus
  reason?: string
  preflight: HubPreflight
  checked: number
  mismatched: number
  table_counts?: CopyTable[]
  finished_at?: string
}

export interface HubSummary {
  databases: number
  selected: number
  blocked: number
  warnings: number
  verified: number
  failed: number
  copying: number
  total_bytes: number
  required_bytes: number
  estimate_seconds: number
  can_apply: boolean
}

export interface HubSession {
  id: string
  engine: string
  host: string
  port: number
  user?: string
  server_version: string
  free_bytes: number
  source_container?: string
  helper_network?: string
  step: HubStep
  password_held: boolean
  running: boolean
  items: HubItem[]
  summary: HubSummary
  updated_at: string
}

export interface HubSource {
  engine: string
  host: string
  port?: number
  user?: string
  password?: string
  tls?: boolean
  container?: string
}

export interface HubLocalSource {
  container: string
  image: string
  engine: string
  running: boolean
  network?: string
  host?: string
  port?: number
  problem?: string
}

export interface HubSelection {
  source_db: string
  selected?: boolean
  target_name?: string
  target_version?: string
}

export interface HubEnvVar {
  env_var: string
  field: string
  value?: string
  secret?: boolean
}

export interface HubConnection {
  database: string
  engine: string
  host: string
  port: number
  username?: string
  name?: string
  url: string
  env: HubEnvVar[]
  reference: string
  revealed: boolean
}

const base = '/api/v1/migration/hub/sessions'

export const hubKeys = {
  list: ['migration', 'hub', 'sessions'] as const,
  one: (id: string) => ['migration', 'hub', 'session', id] as const,
}

export function useHubSessions() {
  return useQuery({
    queryKey: hubKeys.list,
    queryFn: ({ signal }) =>
      apiRequest<HubSession[]>(base, {
        signal,
        fallbackMessage: 'request failed',
      }),
  })
}

export function useHubLocalSources() {
  return useQuery({
    queryKey: ['migration', 'hub', 'local-sources'] as const,
    queryFn: ({ signal }) =>
      apiRequest<HubLocalSource[]>(
        `${base.replace('/sessions', '')}/local-sources`,
        { signal, fallbackMessage: 'request failed' },
      ),
  })
}

export function useHubSession(id: string | null) {
  return useQuery({
    queryKey: hubKeys.one(id ?? ''),
    enabled: id !== null,
    queryFn: ({ signal }) =>
      apiRequest<HubSession>(`${base}/${encodeURIComponent(id ?? '')}`, {
        signal,
        fallbackMessage: 'request failed',
      }),
    refetchInterval: (q) => (q.state.data?.running ? POLL_2000_MS : false),
  })
}

function useSessionMutation<V>(
  run: (v: V) => Promise<HubSession>,
  idOf: (v: V) => string | null,
) {
  const qc = useQueryClient()
  return useMutation<HubSession, ApiError, V>({
    mutationFn: run,
    onSuccess: (s, v) => {
      qc.setQueryData(hubKeys.one(s.id), s)
      void qc.invalidateQueries({ queryKey: hubKeys.list })
      const id = idOf(v)
      if (id) void qc.invalidateQueries({ queryKey: hubKeys.one(id) })
    },
  })
}

export function useCreateHubSession() {
  return useSessionMutation<HubSource>(
    (src) =>
      apiRequest<HubSession>(base, {
        method: 'POST',
        body: src,
        fallbackMessage: 'request failed',
      }),
    () => null,
  )
}

export function useSelectHubItems() {
  return useSessionMutation<{ id: string; items: HubSelection[] }>(
    ({ id, items }) =>
      apiRequest<HubSession>(`${base}/${encodeURIComponent(id)}/selection`, {
        method: 'PUT',
        body: { items },
        fallbackMessage: 'request failed',
      }),
    (v) => v.id,
  )
}

export function useApplyHubSession() {
  return useSessionMutation<{ id: string; password?: string }>(
    ({ id, password }) =>
      apiRequest<HubSession>(`${base}/${encodeURIComponent(id)}/apply`, {
        method: 'POST',
        body: { password: password || undefined },
        fallbackMessage: 'request failed',
      }),
    (v) => v.id,
  )
}

export function useSetHubStep() {
  return useSessionMutation<{ id: string; step: HubStep }>(
    ({ id, step }) =>
      apiRequest<HubSession>(`${base}/${encodeURIComponent(id)}/step`, {
        method: 'PUT',
        body: { step },
        fallbackMessage: 'request failed',
      }),
    (v) => v.id,
  )
}

export function useDeleteHubSession() {
  const qc = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: (id) =>
      apiRequest<void>(`${base}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'request failed',
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: hubKeys.list }),
  })
}

export function useHubConnection(id: string, db: string, enabled: boolean) {
  return useQuery({
    queryKey: ['migration', 'hub', 'connection', id, db] as const,
    enabled,
    queryFn: ({ signal }) =>
      apiRequest<HubConnection>(
        `${base}/${encodeURIComponent(id)}/items/${encodeURIComponent(db)}/connection`,
        { signal, fallbackMessage: 'request failed' },
      ),
  })
}

export function useRevealHubConnection() {
  return useMutation<HubConnection, ApiError, { id: string; db: string }>({
    mutationFn: ({ id, db }) =>
      apiRequest<HubConnection>(
        `${base}/${encodeURIComponent(id)}/items/${encodeURIComponent(db)}/reveal`,
        { method: 'POST', fallbackMessage: 'request failed' },
      ),
  })
}

export function hubReceiptUrl(id: string): string {
  return `${base}/${encodeURIComponent(id)}/receipt`
}
