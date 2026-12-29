import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface SqliteMove {
  volume?: string
  path?: string
  database?: string
  env_var?: string
  phase: string
  detail?: string
}

export interface SqlitePlan {
  tables: {
    name: string
    rows: number
    columns: { name: string; postgres_type: string }[]
  }[]
  warnings?: string[]
  leftover_sql?: string
}

export interface SqliteMoveRequest {
  volume?: string
  path?: string
  database?: string
  env_var?: string
  confirm?: string
  stop_app?: boolean
}

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/sqlite-move`

function send<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(path, {
    method,
    body,
    fallbackMessage: 'sqlite move request failed',
    signal,
  })
}

const key = (app: string) => ['sqlite-move', app] as const

export function useSqliteMove(app: string, enabled: boolean) {
  return useQuery({
    queryKey: key(app),
    queryFn: ({ signal }) =>
      send<SqliteMove>('GET', base(app), undefined, signal),
    enabled,
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.phase === 'rehearsing' ||
      q.state.data?.phase === 'switching'
        ? 3000
        : false,
  })
}

export function useSqliteFiles(app: string, volume: string) {
  return useQuery({
    queryKey: [...key(app), 'files', volume],
    queryFn: ({ signal }) =>
      send<{ files: string[] }>(
        'GET',
        `${base(app)}/files?volume=${encodeURIComponent(volume)}`,
        undefined,
        signal,
      ),
    enabled: volume !== '',
    retry: false,
  })
}

export function useSqlitePlan(app: string) {
  return useApiMutation({
    fn: (req: SqliteMoveRequest) =>
      send<SqlitePlan>('POST', `${base(app)}/plan`, req),
    invalidate: [],
  })
}

export function useSqliteMoveAction(app: string) {
  return useApiMutation({
    fn: (v: {
      action: 'rehearse' | 'switch' | 'undo'
      req: SqliteMoveRequest
    }) => send<SqliteMove>('POST', `${base(app)}/${v.action}`, v.req),
    invalidate: [key(app)],
  })
}

// ref: 57ed069eb4ef
