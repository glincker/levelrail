// GET /api/v1/sleep/reclaimable (internal/api/squeeze_report.go). and the reclaim-limit apply and revert (internal/api/squeeze_limit.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export interface ReclaimableReport {
  host_total_bytes: number
  host_available_bytes: number
  blocked?: string
  expected_bytes: number
  candidates: {
    app: string
    memory_bytes: number
    expected_bytes: number
    applied?: AppliedReclaimLimit
  }[]
  skipped: { app: string; reason: string; applied?: AppliedReclaimLimit }[]
}

/** The reclaim limit in place on an app; 0 previous bytes means it had none. */
export interface AppliedReclaimLimit {
  previous_memory_bytes: number
  memory_bytes: number
  applied_at: string
}

/** Resolves to null on a server that has no report. */
export async function fetchReclaimableMemory(
  signal?: AbortSignal,
): Promise<ReclaimableReport | null> {
  try {
    return await apiRequest<ReclaimableReport>('/api/v1/sleep/reclaimable', {
      fallbackMessage: 'fetch reclaimable memory failed',
      signal,
    })
  } catch (error) {
    if (
      error instanceof ApiError &&
      (error.status === 404 || error.status === 501)
    ) {
      return null
    }
    throw error
  }
}

export interface ReclaimLimitResult {
  app: string
  previous_memory_bytes: number
  memory_bytes: number
  applied_live: boolean
}

// DEFAULT_MARGIN_PERCENT and newLimitBytes mirror internal/squeeze/limit.go.
export const DEFAULT_MARGIN_PERCENT = 25
export const MAX_MARGIN_PERCENT = 500

export function newLimitBytes(memory: number, marginPercent: number): number {
  const mib = 1024 * 1024
  return Math.ceil((memory + (memory * marginPercent) / 100) / mib) * mib
}

const reclaimLimitPath = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/reclaim-limit`

/** Applies a limit with the given margin; a null margin reverts. */
export function useReclaimLimit(app: string) {
  return useApiMutation({
    fn: (marginPercent: number | null) =>
      apiRequest<ReclaimLimitResult>(reclaimLimitPath(app), {
        ...(marginPercent === null
          ? { method: 'DELETE' }
          : { method: 'POST', body: { margin_percent: marginPercent } }),
        fallbackMessage: 'change memory limit failed',
      }),
    invalidate: [appKeys.detail(app), ['reclaimable-memory']],
  })
}

export function useReclaimableMemory() {
  return useQuery({
    queryKey: ['reclaimable-memory'],
    queryFn: ({ signal }) => fetchReclaimableMemory(signal),
  })
}

// ref: ac626ebbd090
