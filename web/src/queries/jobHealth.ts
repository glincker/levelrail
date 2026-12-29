// Wire types, fetchers and hooks for job health (internal/api/job_health.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type JobFinding =
  | 'out_of_memory'
  | 'never_finishes'
  | 'timeout_too_short'
  | 'longer_than_interval'
  | 'overlaps_itself'
  | 'slower_than_before'
  | 'no_warning_set'

export interface JobHealthChange {
  field:
    | 'timeout_seconds'
    | 'concurrency_policy'
    | 'memory_limit_mb'
    | 'warn_after_seconds'
  from: string
  to: string
}

export interface JobHealthRow {
  app: string
  job_id: string
  name: string
  declared?: boolean
  runs: number
  from?: string
  median_ms: number
  p95_ms: number
  longest_ms: number
  slower_percent?: number
  overlaps: number
  timeouts: number
  memory_kills: number
  effective_timeout_seconds: number
  finding?: JobFinding
  note?: string
  change?: JobHealthChange
  plan_hash?: string
  error?: string
}

export interface JobHealth {
  min_runs: number
  jobs: JobHealthRow[]
  truncated?: boolean
}

export interface JobTuneItem {
  app: string
  job_id: string
  field: JobHealthChange['field']
  from: string
  to: string
  plan_hash: string
}

export interface JobTuneResult {
  app: string
  job_id: string
  field: JobHealthChange['field']
  from: string
  to: string
  status:
    | 'applied'
    | 'would_apply'
    | 'changed'
    | 'refused'
    | 'not_found'
    | 'invalid'
    | 'failed'
  message?: string
  undo_hash?: string
  run_started?: boolean
}

const STALE_MS = 60_000
const jobHealthKey = ['job-health'] as const

async function request<T>(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

/** Job health for one app, or for every visible app when app is empty. */
export function useJobHealth(app: string) {
  return useQuery({
    queryKey: [...jobHealthKey, app],
    queryFn: async ({ signal }): Promise<JobHealth> => {
      const body = await request<Partial<JobHealth>>(
        app
          ? `/api/v1/jobs/health?app=${encodeURIComponent(app)}`
          : '/api/v1/jobs/health',
        'check job health',
        { signal: readSignal(signal) },
      )
      return {
        min_runs: body.min_runs ?? 0,
        jobs: body.jobs ?? [],
        truncated: body.truncated,
      }
    },
    staleTime: STALE_MS,
  })
}

export function useApplyJobTune() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: { items: JobTuneItem[]; run?: boolean }) =>
      request<{ applied: number; results: JobTuneResult[] }>(
        '/api/v1/jobs/health/apply',
        'change job',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
      ),
    invalidate: [jobHealthKey, ['apps']],
  })
}

// ref: 4efb7aad38ee
