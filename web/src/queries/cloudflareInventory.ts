// Matches /api/v1/cloudflare sync, inventory and drift (root only; 501 means no inventory store).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { ApiError } from '../lib/apiError'
import { asCount } from '../lib/utils'
import { useApiMutation } from './useApiMutation'
import { cfRequest } from './cloudflareApi'
import { cfCache } from './cloudflareQueryOptions'

export type InventoryKind = 'zones' | 'dns_records' | 'tunnels'
export type SyncStatus = 'running' | 'success' | 'partial' | 'error'

export interface SyncRun {
  id: string
  batch_id: string
  kind: InventoryKind
  started_at: string
  finished_at?: string
  status: SyncStatus
  counts?: Record<string, number>
  error?: string
}

export interface SyncState {
  last_synced_at?: string
  runs: SyncRun[]
}

export interface InventoryItem {
  kind: InventoryKind
  cf_id: string
  zone_id?: string
  name: string
  managed_by: string
  last_synced_at: string
  drift_state: string
  data?: Record<string, unknown>
}

export interface InventoryList {
  items: InventoryItem[]
  total: number
  limit: number
  offset: number
}

export interface InventorySummary {
  zones: number
  dns_records: number
  tunnels: { total: number; healthy: number }
  drift: number
  last_synced_at?: string
}

export interface DriftDiffLine {
  field: string
  before: unknown
  after: unknown
}

export interface DriftItem extends InventoryItem {
  before?: unknown
  after?: unknown
  diff: DriftDiffLine[]
}

export type DriftAction = 'adopt' | 'ignore' | 'revert'

export interface DriftPlan {
  resource: string
  id: string
  action: string
  before: unknown
  after: unknown
  diff: DriftDiffLine[]
  critical: boolean
  reason?: string
}

export interface DriftResult {
  action?: DriftAction
  plan?: DriftPlan
  dry_run: boolean
  applied: boolean
}

// Poll cadence while a sync run is open.
const SYNC_POLL_MS = 2_000
const BASE = '/api/v1/cloudflare'
export const inventoryKeys = {
  all: ['cloudflare', 'inventory'] as const,
  sync: ['cloudflare', 'inventory', 'sync'] as const,
  summary: ['cloudflare', 'inventory', 'summary'] as const,
  drift: ['cloudflare', 'inventory', 'drift'] as const,
  list: (kind: InventoryKind, zone = '') =>
    ['cloudflare', 'inventory', 'list', kind, zone] as const,
}

export const isInventoryAbsent = (e: unknown) =>
  e instanceof ApiError && e.status === 501

const noRetry501 = (n: number, e: Error) => !isInventoryAbsent(e) && n < 1

export const isSyncRunning = (s?: SyncState) =>
  s?.runs.some((r) => r.status === 'running') === true

// Polls only while a run is open, so an idle page makes no extra requests.
export function useSyncState(enabled: boolean) {
  return useQuery<SyncState, Error>({
    queryKey: inventoryKeys.sync,
    enabled,
    retry: noRetry501,
    refetchInterval: (q) =>
      isSyncRunning(q.state.data) ? SYNC_POLL_MS : false,
    queryFn: ({ signal }) =>
      apiRequest<SyncState>(`${BASE}/sync`, {
        signal,
        fallbackMessage: 'fetch cloudflare sync failed',
      }),
  })
}

export function useStartSync() {
  return useApiMutation<{ run_id: string; kinds: InventoryKind[] }, void>({
    meta: { errorToast: false },
    invalidate: [inventoryKeys.all, ['cloudflare'], ['cloudflare-hub']],
    fn: () =>
      cfRequest<{ run_id: string; kinds: InventoryKind[] }>(`${BASE}/sync`, {
        method: 'POST',
        body: {},
        fallbackMessage: 'start cloudflare sync failed',
      }),
  })
}

// The overview sends drift as {total, by_kind}; an object here must still read as a number.
function toSummary(s: InventorySummary): InventorySummary {
  return {
    ...s,
    zones: asCount(s.zones),
    dns_records: asCount(s.dns_records),
    tunnels: {
      total: asCount(s.tunnels?.total),
      healthy: asCount(s.tunnels?.healthy),
    },
    drift: asCount(s.drift),
  }
}

export function useInventorySummary(enabled: boolean) {
  return useQuery<InventorySummary, Error>({
    ...cfCache('slow'),
    queryKey: inventoryKeys.summary,
    enabled,
    retry: noRetry501,
    queryFn: async ({ signal }): Promise<InventorySummary> =>
      toSummary(
        await apiRequest<InventorySummary>(`${BASE}/inventory/summary`, {
          signal,
          fallbackMessage: 'fetch cloudflare inventory summary failed',
        }),
      ),
  })
}

// Chips are optional decoration, so a failure resolves to no items.
export function useInventoryList(kind: InventoryKind, zone = '') {
  return useQuery<InventoryList, Error>({
    ...cfCache('slow'),
    queryKey: inventoryKeys.list(kind, zone),
    retry: false,
    queryFn: ({ signal }) => {
      const q = new URLSearchParams({ kind, limit: '500' })
      if (zone) q.set('zone', zone)
      return apiRequest<InventoryList>(`${BASE}/inventory?${q.toString()}`, {
        signal,
        fallbackMessage: 'fetch cloudflare inventory failed',
      })
    },
  })
}

export function useDriftList(enabled = true) {
  return useQuery<{ items: DriftItem[] }, Error>({
    ...cfCache('short'),
    queryKey: inventoryKeys.drift,
    enabled,
    retry: noRetry501,
    queryFn: ({ signal }) =>
      apiRequest<{ items: DriftItem[] }>(`${BASE}/drift`, {
        signal,
        fallbackMessage: 'fetch cloudflare drift failed',
      }),
  })
}

export function useDriftAction() {
  return useApiMutation<
    DriftResult,
    { item: InventoryItem; action: DriftAction; dry_run?: boolean }
  >({
    meta: { errorToast: false },
    // A dry run changes nothing, so only an applied action refreshes the lists.
    invalidate: (vars) => (vars.dry_run ? [] : [inventoryKeys.all]),
    fn: ({ item, action, dry_run }) =>
      apiRequest<DriftResult>(`${BASE}/drift/${item.kind}/${item.cf_id}`, {
        method: 'POST',
        body: { action, dry_run },
        fallbackMessage: 'cloudflare drift action failed',
      }),
  })
}

// ref: 42334eada77e
