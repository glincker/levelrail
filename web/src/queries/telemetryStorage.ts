// Queries and mutations for /api/v1/system/telemetry/storage.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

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

async function json<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useTelemetryStorage() {
  return useQuery({
    queryKey: telemetryStorageKey,
    queryFn: async ({ signal }) =>
      json<TelemetryStorage>(
        await fetch(BASE, { signal: readSignal(signal) }),
        'load telemetry storage',
      ),
    staleTime: 30_000,
  })
}

export function usePreviewTelemetryStorage() {
  return useApiMutation<TelemetryPreview, number | undefined>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async (budgetMB) =>
      json<TelemetryPreview>(
        await fetch(`${BASE}/preview`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(
            budgetMB === undefined ? {} : { budget_mb: budgetMB },
          ),
        }),
        'preview telemetry budget',
      ),
  })
}

export function useReclaimTelemetryStorage() {
  return useApiMutation<TelemetryReclaim>({
    meta: { errorToast: false },
    invalidate: [[...telemetryStorageKey]],
    fn: async () =>
      json<TelemetryReclaim>(
        await fetch(`${BASE}/reclaim`, { method: 'POST' }),
        'trim telemetry',
      ),
  })
}

// ref: 98db5295cb29
