// /api/v1/databases/{name}/sql-schedules (internal/api/database_sql_schedules.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import type { DbCell } from '../types/databaseViewer'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'

export type SqlRunStatus =
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'timed_out'
  | 'unknown'
  | 'skipped'
  | 'missed'
  | 'interrupted'

export interface SqlRun {
  id: string
  due_at: string
  status: SqlRunStatus
  reason?: string
  // Absent when the engine returned no result set.
  row_count?: number
  truncated?: boolean
  first_rows?: { columns: string[]; rows: DbCell[][] | null }
  duration_ms: number
  started_at: string
  finished_at?: string
}

export interface SqlSchedule {
  id: string
  name: string
  // Secrets are masked, so this text is for reading only and never goes into a new schedule.
  sql: string
  writes: boolean
  cron: string
  timezone: string
  enabled: boolean
  paused_reason?: string
  next_run_at?: string
  last_run?: SqlRun
  created_at: string
}

export interface NewSqlSchedule {
  name: string
  sql: string
  cron: string
  timezone: string
  writes: boolean
}

export interface SqlScheduleEdit {
  id: string
  name: string
  cron: string
  timezone: string
}

const base = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/sql-schedules`

export const sqlScheduleKeys = {
  all: (name: string) =>
    [...databaseKeys.detail(name), 'sql-schedules'] as const,
  runs: (name: string, id: string) =>
    [...sqlScheduleKeys.all(name), 'runs', id] as const,
}

/** The last result is in doubt: the change may be applied, so it must not simply run again. */
export function isUnclearRun(run: SqlRun | undefined): boolean {
  return run?.status === 'unknown' || run?.status === 'interrupted'
}

// The server answers these before it starts anything.
const NOT_STARTED_STATUS = new Set([501, 503])

/** True when a failed request leaves it open whether the server acted on it. */
export function mayHaveStarted(err: unknown): boolean {
  if (!(err instanceof ApiError)) return true
  return (
    err.status === 408 ||
    (err.status >= 500 && !NOT_STARTED_STATUS.has(err.status))
  )
}

export function useSqlSchedules(name: string) {
  return useQuery({
    queryKey: sqlScheduleKeys.all(name),
    queryFn: async ({ signal }) =>
      (await apiRequest<SqlSchedule[] | null>(base(name), {
        fallbackMessage: 'scheduled SQL request failed',
        signal,
      })) ?? [],
    refetchInterval: (query) =>
      pollMs(
        query.state.data?.some((s) => s.last_run?.status === 'running')
          ? 'active'
          : 'steady',
      ),
  })
}

export function useSqlScheduleRuns(name: string, id: string) {
  return useQuery({
    queryKey: sqlScheduleKeys.runs(name, id),
    queryFn: async ({ signal }) =>
      (await apiRequest<SqlRun[] | null>(
        `${base(name)}/${encodeURIComponent(id)}/runs`,
        { fallbackMessage: 'scheduled SQL runs request failed', signal },
      )) ?? [],
    refetchInterval: (query) =>
      pollMs(
        query.state.data?.some((r) => r.status === 'running')
          ? 'active'
          : 'steady',
      ),
  })
}

export function useCreateSqlSchedule(name: string) {
  return useApiMutation<SqlSchedule, NewSqlSchedule>({
    meta: { errorToast: false },
    fn: ({ writes, ...body }) =>
      apiRequest<SqlSchedule>(writes ? `${base(name)}/write` : base(name), {
        method: 'POST',
        body: writes ? { ...body, confirm: name } : body,
        fallbackMessage: 'schedule SQL failed',
      }),
    invalidate: [sqlScheduleKeys.all(name), ['schedule-overview']],
  })
}

export function useUpdateSqlSchedule(name: string) {
  return useApiMutation<SqlSchedule, SqlScheduleEdit>({
    meta: { errorToast: false },
    fn: ({ id, ...body }) =>
      apiRequest<SqlSchedule>(`${base(name)}/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        body,
        fallbackMessage: 'edit scheduled SQL failed',
      }),
    invalidate: [sqlScheduleKeys.all(name), ['schedule-overview']],
  })
}

export function useSwitchSqlSchedule(name: string) {
  return useApiMutation<SqlSchedule, { id: string; on: boolean }>({
    fn: ({ id, on }) =>
      apiRequest<SqlSchedule>(
        `${base(name)}/${encodeURIComponent(id)}/${on ? 'resume' : 'pause'}`,
        { method: 'POST', fallbackMessage: 'change scheduled SQL failed' },
      ),
    invalidate: [
      sqlScheduleKeys.all(name),
      ['schedule-overview'],
      ['attention-feed'],
    ],
  })
}

export function useDeleteSqlSchedule(name: string) {
  return useApiMutation<null, string>({
    fn: (id) =>
      apiRequest<null>(`${base(name)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete scheduled SQL failed',
      }),
    invalidate: [
      sqlScheduleKeys.all(name),
      ['schedule-overview'],
      ['attention-feed'],
    ],
  })
}

/** Starts one run now. It is sent once: after a lost answer the caller reads the runs again. */
export function useRunSqlSchedule(name: string) {
  return useApiMutation<SqlRun, { id: string; writes: boolean }>({
    meta: { errorToast: false },
    fn: ({ id, writes }) =>
      apiRequest<SqlRun>(`${base(name)}/${encodeURIComponent(id)}/run`, {
        method: 'POST',
        body: writes ? { confirm: name } : undefined,
        fallbackMessage: 'run scheduled SQL failed',
      }),
    invalidate: [sqlScheduleKeys.all(name)],
  })
}

// ref: 09733d725633
