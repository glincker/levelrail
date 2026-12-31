import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { ApiError } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export type RollbackVerdict = 'breaking' | 'additive' | 'none' | 'unknown'

export interface RollbackReason {
  object: string
  table?: string
  name: string
  change: string
  at?: string
  deploy_id?: string
}

export interface RollbackDatabase {
  /** Empty when the caller may not read the database. */
  name: string
  engine?: string
  verdict: RollbackVerdict
  /** Set only with verdict unknown: why it could not be judged. */
  why?: string
  env_keys?: string[] | null
  reasons?: RollbackReason[] | null
  checked_at?: string | null
  recovery?: {
    snapshot?: {
      deploy_id: string
      taken_at: string
      size_bytes?: number
    } | null
    point_in_time?: { suggested_at: string } | null
  } | null
  details_hidden?: boolean
}

export interface RollbackData {
  verdict: RollbackVerdict
  databases: RollbackDatabase[]
}

const key = (app: string, deployId: string) =>
  ['rollback-data', app, deployId] as const

async function fetchRollbackData(
  app: string,
  deployId: string,
  refresh: boolean,
  signal?: AbortSignal,
): Promise<RollbackData> {
  const data = await apiRequest<RollbackData>(
    `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(deployId)}/rollback-data${refresh ? '/refresh' : ''}`,
    {
      method: refresh ? 'POST' : 'GET',
      signal,
      fallbackMessage: 'database check failed',
    },
  )
  // A shape we cannot read must fail, so it is never taken for a clean check.
  if (!data || !Array.isArray(data.databases))
    throw new Error('database check returned an unknown answer')
  return data
}

export function useRollbackData(
  app: string,
  deployId: string | undefined,
  enabled: boolean,
) {
  return useQuery({
    queryKey: key(app, deployId ?? ''),
    queryFn: ({ signal }) =>
      fetchRollbackData(app, deployId ?? '', false, signal),
    enabled: enabled && !!deployId,
    retry: false,
  })
}

export function useRefreshRollbackData(app: string, deployId: string) {
  const queryClient = useQueryClient()
  return useApiMutation<RollbackData, void, ApiError>({
    invalidate: [],
    fn: () => fetchRollbackData(app, deployId, true),
    onSuccess: (data) => {
      queryClient.setQueryData(key(app, deployId), data)
    },
  })
}

// ref: 92650b960b12
