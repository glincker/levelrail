import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

// Matches internal/dbupgrade's Status.
export interface DatabaseCatalogStatus {
  source: string
  remote_enabled: boolean
  disabled_reason?: string
  last_checked?: string
  last_error?: string
}

const KEY = ['database-catalog'] as const

async function call(
  url: string,
  init?: RequestInit,
): Promise<DatabaseCatalogStatus> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `database catalog failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseCatalogStatus
}

export function useDatabaseCatalog() {
  return useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) =>
      call('/api/v1/database-catalog', { signal: readSignal(signal) }),
  })
}

export function useRefreshDatabaseCatalog() {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    fn: () => call('/api/v1/database-catalog/refresh', { method: 'POST' }),
    onSuccess: (data) => void queryClient.setQueryData(KEY, data),
    invalidate: [],
    invalidateOnError: [KEY],
  })
}

export function useSetDatabaseCatalogRemote() {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    fn: (remote_enabled: boolean) =>
      call('/api/v1/settings/database-catalog', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ remote_enabled }),
      }),
    invalidate: [],
    onSuccess: (data) => void queryClient.setQueryData(KEY, data),
  })
}

// ref: 2e6ac1c3ccec
