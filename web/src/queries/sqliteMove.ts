import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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
}

export interface SqliteMoveRequest {
  volume?: string
  path?: string
  database?: string
  env_var?: string
  confirm?: string
}

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/sqlite-move`

function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  return apiRequest<T>(path, {
    method,
    body,
    fallbackMessage: 'sqlite move request failed',
  })
}

const key = (app: string) => ['sqlite-move', app] as const

export function useSqliteMove(app: string, enabled: boolean) {
  return useQuery({
    queryKey: key(app),
    queryFn: () => send<SqliteMove>('GET', base(app)),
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
    queryFn: () =>
      send<{ files: string[] }>(
        'GET',
        `${base(app)}/files?volume=${encodeURIComponent(volume)}`,
      ),
    enabled: volume !== '',
    retry: false,
  })
}

export function useSqlitePlan(app: string) {
  return useMutation({
    mutationFn: (req: SqliteMoveRequest) =>
      send<SqlitePlan>('POST', `${base(app)}/plan`, req),
  })
}

export function useSqliteMoveAction(app: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (v: {
      action: 'rehearse' | 'switch' | 'undo'
      req: SqliteMoveRequest
    }) => send<SqliteMove>('POST', `${base(app)}/${v.action}`, v.req),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: key(app) })
    },
  })
}
