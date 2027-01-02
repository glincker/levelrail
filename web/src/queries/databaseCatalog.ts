import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { CATALOG_STALE_MS } from '../lib/queryStale'
import { apiRequest } from '@/lib/apiRequest'

// Matches internal/dbupgrade's Status.
export interface DatabaseCatalogStatus {
  source: string
  remote_enabled: boolean
  disabled_reason?: string
  last_checked?: string
  last_error?: string
}

const KEY = ['database-catalog'] as const

export function useDatabaseCatalog() {
  return useQuery({
    queryKey: KEY,
    staleTime: CATALOG_STALE_MS,
    queryFn: ({ signal }) =>
      apiRequest<DatabaseCatalogStatus>('/api/v1/database-catalog', {
        signal,
        fallbackMessage: 'database catalog failed',
      }),
  })
}

export function useRefreshDatabaseCatalog() {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    fn: () =>
      apiRequest<DatabaseCatalogStatus>('/api/v1/database-catalog/refresh', {
        method: 'POST',
        fallbackMessage: 'database catalog failed',
      }),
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
      apiRequest<DatabaseCatalogStatus>('/api/v1/settings/database-catalog', {
        method: 'PUT',
        body: { remote_enabled },
        fallbackMessage: 'database catalog failed',
      }),
    invalidate: [],
    onSuccess: (data) => void queryClient.setQueryData(KEY, data),
  })
}

// ref: 2e6ac1c3ccec
