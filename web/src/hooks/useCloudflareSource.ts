import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { cloudflareHubQueryOptions } from '../queries/cloudflareHub'
import {
  PENDING_REFETCH_MS,
  deriveSource,
  readStoredSource,
  writeStoredSource,
  type CloudflareMeta,
  type SourceFilter,
} from '../lib/cloudflareSource'

// The hub query is shared and cached, so this adds no fetch of its own.
export function useCloudflareConnected(): boolean {
  const { data } = useQuery(cloudflareHubQueryOptions())
  return data?.connected === true
}

// URL param first, then the remembered choice; hidden without a connection.
export function useSourceFilter(
  urlValue: unknown,
  setUrl: (next: SourceFilter) => void,
) {
  const connected = useCloudflareConnected()
  const source = deriveSource(urlValue, readStoredSource(), connected)
  const set = (next: SourceFilter) => {
    writeStoredSource(next)
    setUrl(next)
  }
  return { connected, source, setSource: set }
}

// One quiet re-read after a cold Cloudflare cache, never a polling loop.
export function usePendingRefetch(
  meta: CloudflareMeta | undefined,
  refetch: () => unknown,
) {
  const pending = meta?.pending === true
  useEffect(() => {
    if (!pending) return
    const id = window.setTimeout(() => {
      void refetch()
    }, PENDING_REFETCH_MS)
    return () => {
      window.clearTimeout(id)
    }
  }, [pending, refetch])
  return pending
}
