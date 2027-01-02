// Queries and mutations for /api/v1/system/telemetry/storage.

import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

export type TelemetrySourceId =
  | 'metrics'
  | 'logs'
  | 'traces'
  | 'errors'
  | 'requests'
  | 'deploy_logs'
  | 'other'

export interface TelemetrySource {
  source: TelemetrySourceId
  bytes: number
  rows: number
  trimmable: boolean
  growth_bytes_per_day: number
}

export interface TelemetryStorage {
  budget_bytes: number
  budget_auto: boolean
  enforce: boolean
  live_bytes: number
  over_budget: boolean
  days_until_full: number | null
  sources: TelemetrySource[]
}

export interface TelemetryCut {
  source: TelemetrySourceId
  rows: number
  bytes: number
  until?: string
  apps: string[]
}

export interface TelemetryPreview {
  over_budget: boolean
  need_bytes: number
  unmet_bytes: number
  cuts: TelemetryCut[]
}

export interface TelemetryReclaim {
  before_bytes: number
  after_bytes: number
  done: boolean
}

const BASE = '/api/v1/system/telemetry/storage'

export const telemetryStorageKey = ['system', 'telemetry-storage'] as const

export function useTelemetryStorage() {
  return useQuery({
    queryKey: telemetryStorageKey,
    queryFn: async ({ signal }) =>
      apiRequest<TelemetryStorage>(BASE, {
        signal,
        fallbackMessage: 'load telemetry storage failed',
      }),
    staleTime: 30_000,
  })
}

export function usePreviewTelemetryStorage() {
  return useApiMutation<TelemetryPreview, number | undefined>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async (budgetMB) =>
      apiRequest<TelemetryPreview>(`${BASE}/preview`, {
        method: 'POST',
        body: budgetMB === undefined ? {} : { budget_mb: budgetMB },
        fallbackMessage: 'preview telemetry budget failed',
      }),
  })
}

export function useReclaimTelemetryStorage() {
  return useApiMutation<TelemetryReclaim>({
    meta: { errorToast: false },
    invalidate: [[...telemetryStorageKey]],
    fn: async () =>
      apiRequest<TelemetryReclaim>(`${BASE}/reclaim`, {
        method: 'POST',
        fallbackMessage: 'trim telemetry failed',
      }),
  })
}

// ref: 98db5295cb29
