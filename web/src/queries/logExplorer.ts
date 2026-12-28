// Query hooks for the log explorer: error signatures
// (GET /api/v1/apps/{name}/logs/signatures) and saved queries
// (/api/v1/logs/queries).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  LogSignatures,
  SavedLogQuery,
  SavedLogQueryRequest,
} from '../types/logExplorer'
import { logSearchKeys } from './logs'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export const logExplorerKeys = {
  signatures: (
    appName: string,
    fromIso: string,
    toIso: string,
    level: string,
    baseline: boolean,
    limit: number,
  ) =>
    [
      ...logSearchKeys.all(appName),
      'signatures',
      fromIso,
      toIso,
      level,
      baseline,
      limit,
    ] as const,
  saved: (appName: string) => ['log-queries', appName] as const,
}

export interface SignatureParams {
  from: Date
  to: Date
  level?: string
  baseline?: boolean
  limit?: number
}

export async function fetchLogSignatures(
  appName: string,
  p: SignatureParams,
  signal?: AbortSignal,
): Promise<LogSignatures> {
  const q = new URLSearchParams({
    from: p.from.toISOString(),
    to: p.to.toISOString(),
  })
  if (p.level) {
    q.set('level', p.level)
  }
  if (p.baseline) {
    q.set('baseline', 'true')
  }
  if (p.limit) {
    q.set('limit', String(p.limit))
  }
  return apiRequest<LogSignatures>(
    `/api/v1/apps/${encodeURIComponent(appName)}/logs/signatures?${q.toString()}`,
    { fallbackMessage: 'fetch log signatures failed', signal },
  )
}

export function logSignaturesQueryOptions(appName: string, p: SignatureParams) {
  return queryOptions({
    queryKey: logExplorerKeys.signatures(
      appName,
      p.from.toISOString(),
      p.to.toISOString(),
      p.level ?? '',
      p.baseline ?? false,
      p.limit ?? 0,
    ),
    queryFn: ({ signal }) => fetchLogSignatures(appName, p, signal),
  })
}

export function useLogSignatures(appName: string, p: SignatureParams) {
  return useQuery(logSignaturesQueryOptions(appName, p))
}

async function savedQueryError(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function useSavedLogQueries(appName: string) {
  return useQuery({
    queryKey: logExplorerKeys.saved(appName),
    queryFn: async ({ signal }): Promise<SavedLogQuery[]> => {
      const body = await apiRequest<{ queries?: SavedLogQuery[] }>(
        `/api/v1/logs/queries?app=${encodeURIComponent(appName)}`,
        { fallbackMessage: 'list saved log queries failed', signal },
      )
      return body.queries ?? []
    },
  })
}

export function useSaveLogQuery(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (req: SavedLogQueryRequest): Promise<SavedLogQuery> => {
      return apiRequest<SavedLogQuery>('/api/v1/logs/queries', {
        method: 'POST',
        body: req,
        fallbackMessage: 'save log query failed',
      })
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: logExplorerKeys.saved(appName),
      })
    },
  })
}

export function useDeleteLogQuery(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (id: string): Promise<void> => {
      const res = await fetch(
        `/api/v1/logs/queries/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) {
        throw await savedQueryError(res, 'delete log query')
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: logExplorerKeys.saved(appName),
      })
    },
  })
}
