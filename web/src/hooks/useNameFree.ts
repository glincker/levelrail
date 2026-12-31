import { useQuery } from '@tanstack/react-query'
import { useDebouncedValue } from './useDebouncedValue'

export type NameKind = 'app' | 'database'

export const NAME_CHECK_DEBOUNCE_MS = 400

const NAME_PATHS: Record<NameKind, string> = {
  app: '/api/v1/apps',
  database: '/api/v1/databases',
}

/** true when the name is free, false when taken, undefined while unknown. */
export function useNameFree(kind: NameKind, name: string, enabled: boolean) {
  const debounced = useDebouncedValue(name.trim(), NAME_CHECK_DEBOUNCE_MS)
  const active = enabled && debounced !== '' && debounced === name.trim()
  const query = useQuery({
    queryKey: [kind === 'app' ? 'apps' : 'databases', 'name-check', debounced],
    queryFn: async ({ signal }) => {
      const res = await fetch(
        `${NAME_PATHS[kind]}/${encodeURIComponent(debounced)}`,
        { signal },
      )
      return !res.ok
    },
    enabled: active,
    retry: false,
    staleTime: 0,
  })
  return active && query.isSuccess ? query.data : undefined
}

// ref: 723ae41c7845
