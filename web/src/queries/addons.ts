import { queryOptions, useQuery } from '@tanstack/react-query'
import { loadInstalledAddons } from '../i18n/addons'

export const addonsKeys = { all: ['addons'] as const }

// Data is null when add-ons are off (the API answers 404) or the request failed.
export function addonsQueryOptions() {
  return queryOptions({
    queryKey: addonsKeys.all,
    queryFn: () => loadInstalledAddons(),
    staleTime: 5 * 60_000,
  })
}

export function useAddons() {
  return useQuery(addonsQueryOptions())
}
