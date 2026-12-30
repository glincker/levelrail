import {
  queryOptions,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { loadInstalledAddonsStrict, resetAddonCache } from '../i18n/addons'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export const addonsKeys = {
  all: ['addons'] as const,
  index: ['addons-index'] as const,
}

const STALE_MS = 5 * 60_000

// Data is null when add-ons are off (the API answers 404); a failed request is an error.
// A null answer stays fresh: the loader remembers a 404 for the session, so polling would only repeat it.
export function addonsQueryOptions(enabled = true) {
  return queryOptions({
    queryKey: addonsKeys.all,
    queryFn: () => loadInstalledAddonsStrict(),
    staleTime: (q) => (q.state.data === null ? Infinity : STALE_MS),
    enabled,
  })
}

// Signed-out screens never ask the server for add-ons.
export function useAddons(needed = true) {
  const signedIn = useAuthUsername() !== null
  return useQuery(addonsQueryOptions(signedIn && needed))
}

export interface AvailableAddon {
  id: string
  kind: string
  version: string
  publisher: string
  summary: string
  installed: boolean
  installed_version?: string
  revoked: boolean
}

export interface AddonIndex {
  loaded: boolean
  generated_at: string
  // Why the cached index could not be trusted, when it could not.
  error?: string
  addons: AvailableAddon[]
}

export function useAddonIndex(enabled: boolean) {
  return useQuery({
    queryKey: addonsKeys.index,
    queryFn: ({ signal }) =>
      apiRequest<AddonIndex>('/api/v1/addons/index', {
        fallbackMessage: 'load add-on index failed',
        signal,
      }),
    enabled,
    retry: false,
  })
}

// The installed list is cached for the session by the language loader, so drop that first.
async function refetchAddons(client: QueryClient): Promise<void> {
  resetAddonCache()
  await Promise.all([
    client.invalidateQueries({ queryKey: addonsKeys.all }),
    client.invalidateQueries({ queryKey: addonsKeys.index }),
  ])
}

function useAddonMutation<TVars>(fn: (vars: TVars) => Promise<unknown>) {
  const client = useQueryClient()
  return useApiMutation<unknown, TVars>({
    meta: { errorToast: false },
    fn,
    invalidate: [],
    onSuccess: () => refetchAddons(client),
  })
}

export function useRefreshAddonIndex() {
  return useAddonMutation<void>(() =>
    apiRequest('/api/v1/addons/refresh', {
      method: 'POST',
      fallbackMessage: 'refresh add-on index failed',
    }),
  )
}

export function useInstallAddon() {
  return useAddonMutation(({ id, version }: { id: string; version: string }) =>
    apiRequest('/api/v1/addons/install', {
      method: 'POST',
      body: { id, version },
      fallbackMessage: 'install add-on failed',
    }),
  )
}

export function useInstallAddonFile() {
  // The signed bytes go up untouched, so this cannot use the JSON helper.
  return useAddonMutation(async (file: File) => {
    const res = await fetch('/api/v1/addons/install-file', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: file,
    })
    if (!res.ok) {
      throw new ApiError(
        res.status,
        await readErrorMessage(res, `install pack file failed: ${res.status}`),
      )
    }
    return null
  })
}

export function useRollbackAddon() {
  return useAddonMutation((id: string) =>
    apiRequest(`/api/v1/addons/${encodeURIComponent(id)}/rollback`, {
      method: 'POST',
      fallbackMessage: 'roll back add-on failed',
    }),
  )
}
