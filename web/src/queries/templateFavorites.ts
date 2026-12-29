import {
  queryOptions,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

// Per-user starred and recent templates: internal/api/me_template_favorites.go.
const ENDPOINT = '/api/v1/me/preferences/template-favorites'
const RECENT_SHOWN = 6

export interface TemplateFavorites {
  favorites: string[]
  recent: string[]
}

const strings = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []

/** null means the server has no store for it or refuses the caller. */
async function fetchTemplateFavorites(
  signal?: AbortSignal,
): Promise<TemplateFavorites | null> {
  const res = await fetch(ENDPOINT, {
    cache: 'no-store',
    signal: readSignal(signal),
  })
  if (res.status === 404 || res.status === 403 || res.status === 501) {
    return null
  }
  if (!res.ok) {
    throw new ApiError(res.status, `favorites failed: ${String(res.status)}`)
  }
  const body = (await res.json()) as Partial<TemplateFavorites> | null
  return {
    favorites: strings(body?.favorites),
    recent: strings(body?.recent),
  }
}

async function putTemplateFavorites(doc: TemplateFavorites): Promise<void> {
  const res = await fetch(ENDPOINT, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(doc),
  })
  if (!res.ok) {
    throw new ApiError(res.status, `favorites failed: ${String(res.status)}`)
  }
}

export const templateFavoritesQueryOptions = () =>
  queryOptions({
    queryKey: ['me', 'preferences', 'template-favorites'] as const,
    queryFn: ({ signal }) => fetchTemplateFavorites(signal),
    staleTime: 60_000,
    retry: false,
  })

export function useTemplateFavorites() {
  const queryClient = useQueryClient()
  const { data } = useQuery(templateFavoritesQueryOptions())
  const { queryKey } = templateFavoritesQueryOptions()
  const save = useApiMutation<void, TemplateFavorites>({
    fn: putTemplateFavorites,
    invalidate: [queryKey],
    onError: () => {
      void queryClient.invalidateQueries({ queryKey })
    },
  })

  function toggle(id: string) {
    const doc = queryClient.getQueryData(queryKey)
    if (!doc) return
    const favorites = doc.favorites.includes(id)
      ? doc.favorites.filter((x) => x !== id)
      : [...doc.favorites, id]
    const next = { ...doc, favorites }
    queryClient.setQueryData(queryKey, next)
    save.mutate(next)
  }

  return { doc: data ?? undefined, toggle }
}

/** Moves a template to the front of the recent list. Best effort: never blocks a deploy. */
export async function recordRecentTemplate(
  queryClient: QueryClient,
  id: string,
): Promise<void> {
  try {
    const doc = await queryClient.fetchQuery(templateFavoritesQueryOptions())
    if (!doc) return
    const recent = [id, ...doc.recent.filter((x) => x !== id)].slice(
      0,
      RECENT_SHOWN,
    )
    const next = { ...doc, recent }
    queryClient.setQueryData(templateFavoritesQueryOptions().queryKey, next)
    await putTemplateFavorites(next)
  } catch {
    // The recent list is a convenience; a failed save only loses ordering.
  }
}

// ref: b95c54da1a50
