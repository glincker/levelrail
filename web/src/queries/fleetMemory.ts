// GET /api/v1/fleet-audit/memory-plan and POST .../memory-limits (internal/api/fleet_audit_memory.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export type MemoryPlanCode =
  | 'build_only'
  | 'cluster'
  | 'compose'
  | 'history_error'
  | 'live_above_history'
  | 'live_unknown'
  | 'locked'
  | 'no_write'
  | 'not_enough_data'
  | 'protected'
  | 'spread'
  | 'static_site'
  | 'telemetry_off'
  | 'unchecked'
  | 'workers'

export interface MemoryPlanApp {
  name: string
  server_id: string
  replicas: number
  // False when this list may not write the app; code says why.
  editable: boolean
  code?: MemoryPlanCode
  reason?: string
  stack?: string
  samples: number
  history_seconds: number
  confidence?: 'low' | 'medium' | 'high'
  p95_bytes: number
  p99_bytes: number
  peak_bytes: number
  current_bytes: number
  // Missing when there is too little history to back a value.
  suggested_bytes?: number
  // The lowest value the server accepts with the usage known now.
  minimum_bytes: number
}

export interface MemoryPlanServer {
  id: string
  name: string
  // 0 when the server's size is not known.
  memory_bytes: number
  limit_bytes: number
  suggested_bytes: number
  over_committed: boolean
}

export interface MemoryPlan {
  window_seconds: number
  telemetry_off: boolean
  apps: MemoryPlanApp[]
  // Only sent to a caller who can see every app.
  servers?: MemoryPlanServer[]
}

export interface MemoryLimit {
  name: string
  memory_bytes: number
}

export type MemoryLimitStatus =
  'applied' | 'skipped' | 'refused' | 'denied' | 'not_found' | 'failed'

export interface MemoryLimitResult {
  name: string
  status: MemoryLimitStatus
  message?: string
  memory_bytes: number
  // True when every replica already has the limit.
  applied_live: boolean
  applied_replicas: number
  replicas: number
}

export interface MemoryLimitsResponse {
  results: MemoryLimitResult[]
  counts: Partial<Record<MemoryLimitStatus, number>>
}

// Read once per opened dialog, so the list does not move while values are typed.
export function useMemoryPlan() {
  return useQuery({
    queryKey: ['fleet-memory-plan'],
    queryFn: ({ signal }) =>
      apiRequest<MemoryPlan>('/api/v1/fleet-audit/memory-plan', {
        fallbackMessage: 'memory plan failed',
        signal,
      }),
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  })
}

export function useSetMemoryLimits() {
  return useApiMutation<MemoryLimitsResponse, MemoryLimit[]>({
    meta: { errorToast: false },
    invalidate: [['fleet-audit'], appKeys.all],
    fn: (limits) =>
      apiRequest<MemoryLimitsResponse>('/api/v1/fleet-audit/memory-limits', {
        method: 'POST',
        body: { limits },
        fallbackMessage: 'set memory limits failed',
      }),
  })
}

// ref: 95c1de15e290
