// Fetchers for /api/v1/scheduled-maintenance (internal/api/maintenance_api.go).

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'
import { useApiMutation } from './useApiMutation'

export type MaintenanceScope = 'all' | 'project' | 'app'
export type MaintenanceState = 'scheduled' | 'active' | 'ended'

export interface ScheduledMaintenance {
  id: string
  title: string
  message: string
  scope: MaintenanceScope
  target?: string
  starts_at: string
  ends_at: string
  freeze: boolean
  announce_lead_minutes: number
  announced_at?: string
  state: MaintenanceState
  created_by?: string
  created_at: string
  /** Absent when the server could not tell. */
  silence_alerts?: boolean
  /** The domain whose maintenance owns this window; change it there. */
  linked_domain?: string
  ongoing?: boolean
}

export interface ChangedMaintenance extends ScheduledMaintenance {
  notice?: 'sent' | 'failed' | 'no_channels'
}

export interface CreateScheduledMaintenance {
  title: string
  message?: string
  scope: MaintenanceScope
  target?: string
  starts_at: string
  ends_at: string
  freeze: boolean
  announce_lead_minutes: number
  silence_alerts: boolean
}

export interface MaintenancePlanRequest {
  scope: MaintenanceScope
  target?: string
  starts_at: string
  ends_at: string
}

export interface AlertKindGroup {
  group: string
  kinds: string[]
}

export interface PlannedRun {
  kind: string
  resource_type: string
  targets: string[]
  label?: string
  at: string
  command?: string
}

export interface MaintenancePlan {
  quiet: AlertKindGroup[]
  shared_firing: AlertKindGroup[]
  still_firing: AlertKindGroup[]
  apps: string[]
  hidden_apps: number
  silence_allowed: boolean
  scheduled: PlannedRun[]
  truncated: boolean
}

export const maintenanceKeys = {
  all: ['scheduled-maintenance'] as const,
  list: () => [...maintenanceKeys.all, 'list'] as const,
  banner: () => [...maintenanceKeys.all, 'banner'] as const,
  plan: (req: MaintenancePlanRequest | null) =>
    [...maintenanceKeys.all, 'plan', req] as const,
}

const BASE = '/api/v1/scheduled-maintenance'
const BANNER_REFETCH_MS = pollMs('idle')

async function readList(url: string, signal?: AbortSignal) {
  const res = await fetch(url, { signal })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `load maintenance failed: ${res.status}`),
    )
  }
  return ((await res.json()) as ScheduledMaintenance[] | null) ?? []
}

export function useScheduledMaintenance() {
  return useQuery({
    queryKey: maintenanceKeys.list(),
    queryFn: ({ signal }) => readList(BASE, signal),
  })
}

/** Windows the dashboard banner shows: active, or inside their lead time. */
export function useMaintenanceBanner() {
  return useQuery({
    queryKey: maintenanceKeys.banner(),
    queryFn: ({ signal }) => readList(`${BASE}?current=true`, signal),
    refetchInterval: BANNER_REFETCH_MS,
    staleTime: BANNER_REFETCH_MS / 2,
    retry: false,
  })
}

/** What a window would mute and what runs inside it; null waits for a full form. */
export function useMaintenancePlan(req: MaintenancePlanRequest | null) {
  return useQuery({
    queryKey: maintenanceKeys.plan(req),
    queryFn: ({ signal }) =>
      apiRequest<MaintenancePlan>(`${BASE}/plan`, {
        method: 'POST',
        body: req,
        signal,
        fallbackMessage: 'plan maintenance failed',
      }),
    enabled: req !== null,
    retry: false,
  })
}

export function useCreateScheduledMaintenance() {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async ({
      idempotencyKey,
      ...body
    }: CreateScheduledMaintenance & {
      idempotencyKey: string
    }): Promise<ScheduledMaintenance> => {
      const res = await fetch(BASE, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': idempotencyKey,
        },
        body: JSON.stringify(body),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `schedule maintenance failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as ScheduledMaintenance
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: maintenanceKeys.all }),
  })
}

/** Moves the end of a window; a deploy freeze and an alert silence follow it. */
export function useExtendMaintenance() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ id, ...body }: { id: string; ends_at: string; notify: boolean }) =>
      apiRequest<ChangedMaintenance>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        body,
        fallbackMessage: 'extend maintenance failed',
      }),
    invalidate: [maintenanceKeys.all],
  })
}

export function useEndMaintenance() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ id, notify }: { id: string; notify: boolean }) =>
      apiRequest<ChangedMaintenance>(`${BASE}/${encodeURIComponent(id)}/end`, {
        method: 'POST',
        body: { notify },
        fallbackMessage: 'end maintenance failed',
      }),
    invalidate: [maintenanceKeys.all],
  })
}

export function useDeleteScheduledMaintenance() {
  return useApiMutation({
    fn: async (id: string): Promise<void> => {
      const res = await fetch(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `remove maintenance failed: ${res.status}`,
          ),
        )
      }
    },
    invalidate: [maintenanceKeys.all],
  })
}
