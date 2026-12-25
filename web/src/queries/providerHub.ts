import {
  useInfiniteQuery,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { useDisconnectNodeProvider } from './nodeProvision'
import { useStopPlugin } from './pluginUses'
import { providerCatalogKey } from './providerCatalog'
import { ApiError } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { parseProviderHub, type ProviderHub } from '../lib/providerHub'

export const providerHubKey = (id: string) =>
  ['node-providers', 'hub', id] as const

// A 404 means an older server or an unknown provider: null, never an error.
async function fetchHub(
  id: string,
  cursor: string,
  signal?: AbortSignal,
): Promise<ProviderHub | null> {
  const qs = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  const res = await fetch(
    `/api/v1/node-providers/${encodeURIComponent(id)}/hub${qs}`,
    { signal },
  )
  if (res.status === 404) return null
  if (!res.ok) throw new ApiError(res.status, `fetch hub failed: ${res.status}`)
  return parseProviderHub(await res.json().catch(() => null))
}

/** Summary read for cards: first page only. */
export function useProviderHubSummary(id: string) {
  return useQuery({
    queryKey: [...providerHubKey(id), 'first'],
    retry: false,
    refetchInterval: pollMs('steady'),
    queryFn: ({ signal }) => fetchHub(id, '', signal),
  })
}

/** Full page read: later server pages follow the cursor. */
export function useProviderHub(id: string) {
  return useInfiniteQuery({
    queryKey: [...providerHubKey(id), 'pages'],
    retry: false,
    initialPageParam: '',
    refetchInterval: pollMs('steady'),
    queryFn: ({ pageParam, signal }) => fetchHub(id, pageParam, signal),
    getNextPageParam: (last) => last?.servers.nextCursor || undefined,
  })
}

function useRefreshHub(id: string) {
  const qc = useQueryClient()
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: providerHubKey(id) }),
      qc.invalidateQueries({ queryKey: providerCatalogKey }),
    ])
}

/** Removes the stored credential; servers keep running at the provider. */
export function useDisconnectProviderHub(id: string) {
  const disconnect = useDisconnectNodeProvider()
  const refresh = useRefreshHub(id)
  return {
    ...disconnect,
    mutate: (onDone: () => void, force?: boolean) =>
      disconnect.mutate(
        { provider: id, force },
        {
          onSuccess: () => {
            void refresh()
            onDone()
          },
        },
      ),
  }
}

/** Removes the plugin itself; the plugin name is the provider id. */
export function useUninstallProviderHub(id: string) {
  const remove = useStopPlugin(id, 'remove')
  const refresh = useRefreshHub(id)
  return {
    ...remove,
    mutate: (fingerprint: string, onDone: () => void, onError: () => void) =>
      remove.mutate(fingerprint, {
        onSuccess: () => {
          void refresh()
          onDone()
        },
        onError,
      }),
  }
}

// ref: ae1dde24d320
