// Read-only view of GET /api/v1/imports/platform/databases/{name}: the
// copy status of a database that was created as a migration target. Any
// failure is treated as "no copy info", so the explorer never breaks on it.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { readSignal } from '../lib/apiRequest'

export type DataCopyStatus =
  'pending' | 'copying' | 'verified' | 'failed' | 'unsupported'

export interface DataCopyInfo {
  database: string
  status: DataCopyStatus
  reason?: string
  failure?: {
    code: string
    summary: string
    hint: string
    technical?: string
  }
  checked: number
  mismatched: number
  finished_at?: string
}

const COPY_POLL_MS = 3000

async function fetchDataCopy(
  name: string,
  signal?: AbortSignal,
): Promise<DataCopyInfo | null> {
  try {
    const res = await fetch(
      `/api/v1/imports/platform/databases/${encodeURIComponent(name)}`,
      { signal: readSignal(signal) },
    )
    if (!res.ok) return null
    return (await res.json()) as DataCopyInfo
  } catch {
    return null
  }
}

export function useDatabaseDataCopy(name: string) {
  return useQuery(
    queryOptions({
      queryKey: ['databases', 'detail', name, 'data-copy'] as const,
      queryFn: ({ signal }) => fetchDataCopy(name, signal),
      retry: false,
      staleTime: 30_000,
      refetchInterval: (q) =>
        q.state.data?.status === 'copying' ? COPY_POLL_MS : false,
    }),
  )
}
