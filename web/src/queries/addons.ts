import { queryOptions, useQuery } from '@tanstack/react-query'
import { loadInstalledAddons } from '../i18n/addons'
import { useAuthUsername } from '../hooks/useAuthUsername'

export const addonsKeys = { all: ['addons'] as const }

const STALE_MS = 5 * 60_000

// Data is null when add-ons are off (the API answers 404) or the request failed.
// A null answer stays fresh: the loader remembers a 404 for the session, so polling would only repeat it.
export function addonsQueryOptions(enabled = true) {
  return queryOptions({
    queryKey: addonsKeys.all,
    queryFn: () => loadInstalledAddons(),
    staleTime: (q) => (q.state.data === null ? Infinity : STALE_MS),
    enabled,
  })
}

// Signed-out screens never ask the server for add-ons.
export function useAddons(needed = true) {
  const signedIn = useAuthUsername() !== null
  return useQuery(addonsQueryOptions(signedIn && needed))
}
