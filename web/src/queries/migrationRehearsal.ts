import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import type { SchemaDiff } from './databaseBranches'
import { useApiMutation } from './useApiMutation'

const POLL_MS = 3000

export type RehearsalStatus =
  'copying' | 'running' | 'passed' | 'failed' | 'error'

// Wire shape of internal/api/migration_rehearsal.go.
export interface MigrationRehearsal {
  id: string
  database: string
  image: string
  copy_mode: string
  status: RehearsalStatus
  reason?: string
  exit_code?: number
  duration_ms: number
  output?: string
  schema_diff?: Omit<SchemaDiff, 'branch' | 'against'>
  details_hidden?: boolean
  created_at: string
  finished_at?: string
}

export interface MigrationRehearsals {
  rehearsals: MigrationRehearsal[]
  command?: string
  databases: string[]
}

export interface RehearsalInput {
  image?: string
  database?: string
  command?: string
  skip_env?: string[]
}

const rehearsalsKey = (appName: string) =>
  [...appKeys.detail(appName), 'migration-rehearsals'] as const

const rehearsalsPath = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/migration-rehearsals`

async function readJson<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

/** Polls only while a run is unfinished. */
export function useMigrationRehearsals(appName: string) {
  return useQuery({
    queryKey: rehearsalsKey(appName),
    queryFn: async () =>
      readJson<MigrationRehearsals>(
        await fetch(rehearsalsPath(appName)),
        'list migration rehearsals',
      ),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.rehearsals.some((r) => !r.finished_at)
        ? POLL_MS
        : false,
  })
}

export function useStartRehearsal(appName: string) {
  return useApiMutation({
    fn: async (input: RehearsalInput) =>
      readJson<MigrationRehearsal>(
        await fetch(rehearsalsPath(appName), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        }),
        'start migration rehearsal',
      ),
    invalidate: [rehearsalsKey(appName)],
  })
}
