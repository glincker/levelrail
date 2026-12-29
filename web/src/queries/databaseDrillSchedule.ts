// Per-database restore drill cadence and pass or fail trend
// (GET/PUT /api/v1/databases/{name}/drill-schedule, GET .../drills in
// internal/api/database_drill_schedule.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface DatabaseDrillSchedule {
  database: string
  every: string
  every_hours: number
  inherited: boolean
  effective_hours: number
}

export interface DatabaseDrillEntry {
  id: string
  trigger: string
  status: string
  stage?: string
  checksum_ok: boolean
  restore_ok: boolean
  content_ok: boolean
  bytes: number
  duration_ms: number
  error?: string
  started_at: string
  finished_at?: string
}

export interface DatabaseDrillTrend {
  database: string
  keep: number
  drills: DatabaseDrillEntry[]
}

export const databaseDrillKeys = {
  schedule: (name: string) => ['databases', name, 'drill-schedule'] as const,
  trend: (name: string) => ['databases', name, 'drills'] as const,
}

function base(name: string): string {
  return `/api/v1/databases/${encodeURIComponent(name)}`
}

async function readJSON<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function databaseDrillScheduleQueryOptions(name: string) {
  return queryOptions({
    queryKey: databaseDrillKeys.schedule(name),
    queryFn: async ({ signal }) =>
      readJSON<DatabaseDrillSchedule>(
        await fetch(`${base(name)}/drill-schedule`, {
          signal: readSignal(signal),
        }),
        'fetch drill schedule',
      ),
  })
}

export function useDatabaseDrillSchedule(name: string) {
  return useQuery(databaseDrillScheduleQueryOptions(name))
}

export function useDatabaseDrillTrend(name: string) {
  return useQuery({
    queryKey: databaseDrillKeys.trend(name),
    queryFn: async ({ signal }) =>
      readJSON<DatabaseDrillTrend>(
        await fetch(`${base(name)}/drills`, { signal: readSignal(signal) }),
        'fetch drill trend',
      ),
  })
}

export function useSetDatabaseDrillSchedule(name: string) {
  return useApiMutation<DatabaseDrillSchedule, string>({
    fn: async (every) =>
      readJSON<DatabaseDrillSchedule>(
        await fetch(`${base(name)}/drill-schedule`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ every }),
        }),
        'save drill schedule',
      ),
    invalidate: [databaseDrillKeys.schedule(name)],
  })
}

// ref: 6b0af207d1ce
