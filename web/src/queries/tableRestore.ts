import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import {
  startTableRestoreChecked,
  type TableRestorePlan,
  type TableRestoreRequest,
  type TableRestoreRun,
} from '../lib/tableRestore'
import { useApiMutation } from './useApiMutation'
import { IDEMPOTENCY_HEADER, withIdempotencyKey } from '../lib/idempotencyKey'

const RUNNING_POLL_INTERVAL_MS = 3_000

export const tableRestoreKeys = {
  all: (databaseName: string) =>
    ['databases', databaseName, 'table-restores'] as const,
}

const databasePath = (databaseName: string) =>
  `/api/v1/databases/${encodeURIComponent(databaseName)}`

// GET .../table-restores: the runs since the server started, newest first.
export async function fetchTableRestores(
  databaseName: string,
  signal?: AbortSignal,
): Promise<TableRestoreRun[]> {
  const rows = await apiRequest<TableRestoreRun[] | null>(
    `${databasePath(databaseName)}/table-restores`,
    { fallbackMessage: 'fetch table restores failed', signal },
  )
  return rows ?? []
}

export function useTableRestores(databaseName: string) {
  return useQuery({
    queryKey: tableRestoreKeys.all(databaseName),
    queryFn: ({ signal }) => fetchTableRestores(databaseName, signal),
    staleTime: 0,
    refetchInterval: (query) =>
      query.state.data?.some((r) => r.status === 'running')
        ? RUNNING_POLL_INTERVAL_MS
        : false,
  })
}

// Follows one run. null means the server no longer lists it (it restarted).
export function useTableRestoreRun(
  databaseName: string,
  runId: string | undefined,
) {
  return useQuery({
    queryKey: [...tableRestoreKeys.all(databaseName), runId],
    queryFn: async ({ signal }) =>
      (await fetchTableRestores(databaseName, signal)).find(
        (r) => r.id === runId,
      ) ?? null,
    enabled: runId !== undefined,
    staleTime: 0,
    gcTime: 0,
    refetchInterval: (query) => {
      const run = query.state.data
      if (run === null) return false
      return !run || run.status === 'running' ? RUNNING_POLL_INTERVAL_MS : false
    },
  })
}

function postTableRestore<T>(
  databaseName: string,
  body: TableRestoreRequest,
): Promise<T> {
  const path = `${databasePath(databaseName)}/restore-table`
  return withIdempotencyKey(`${path} ${JSON.stringify(body)}`, (key) =>
    apiRequest<T>(path, {
      method: 'POST',
      body,
      headers: { [IDEMPOTENCY_HEADER]: key },
      fallbackMessage: 'restore table failed',
    }),
  )
}

// Dry run: shows what would happen and changes nothing.
export function usePlanTableRestore(databaseName: string) {
  return useApiMutation<TableRestorePlan, TableRestoreRequest>({
    invalidate: [],
    fn: (req) =>
      postTableRestore<TableRestorePlan>(databaseName, {
        ...req,
        dry_run: true,
      }),
  })
}

export function useStartTableRestore(databaseName: string) {
  const queryClient = useQueryClient()
  // A refused start can still have made a run, so the list is read again either way.
  const refresh = () => {
    void queryClient.invalidateQueries({
      queryKey: tableRestoreKeys.all(databaseName),
    })
  }
  return useApiMutation({
    invalidate: [],
    onSuccess: refresh,
    onError: refresh,
    fn: (req: TableRestoreRequest) =>
      startTableRestoreChecked(req, {
        start: (body) => postTableRestore<TableRestoreRun>(databaseName, body),
        list: () => fetchTableRestores(databaseName),
      }),
  })
}

// ref: 547ae00f89e5
