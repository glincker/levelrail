import { useContext } from 'react'
import {
  QueryClient,
  QueryClientContext,
  useQuery,
} from '@tanstack/react-query'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { dashboardUrlQueryOptions } from '../queries/dashboardUrl'

function isHttpUrl(value: string): boolean {
  try {
    const { protocol } = new URL(value)
    return protocol === 'http:' || protocol === 'https:'
  } catch {
    return false
  }
}

/** The server's own address when it has one, else the address this page was opened on. */
export function serverBase(effectiveUrl: string | undefined): string {
  const saved = effectiveUrl?.trim() ?? ''
  if (isHttpUrl(saved)) return saved.replace(/\/+$/, '')
  return typeof window === 'undefined' ? '' : window.location.origin
}

/** False for an IP, localhost or a bare host name: none is a lasting address for another machine. */
export function isKnownAddress(base: string): boolean {
  if (!isHttpUrl(base)) return false
  const host = new URL(base).hostname.replace(/\.$/, '')
  if (host.startsWith('[') || /^\d{1,3}(\.\d{1,3}){3}$/.test(host)) return false
  if (host === 'localhost' || host.endsWith('.localhost')) return false
  return host.includes('.')
}

/** A full address stays as it is, a path is put on the server base. */
export function serverUrl(base: string, pathOrUrl: string): string {
  if (pathOrUrl === '' || /^https?:\/\//i.test(pathOrUrl)) return pathOrUrl
  return `${base}${pathOrUrl.startsWith('/') ? '' : '/'}${pathOrUrl}`
}

// Lets the hook run in a tree without a provider; nothing is ever fetched through it.
const noClient = new QueryClient()

/**
 * The address to put in anything copied or opened from another machine. The server tells it to
 * signed-in callers only, so a signed-out page uses its own address.
 */
export function useServerBase(): { base: string; known: boolean } {
  const client = useContext(QueryClientContext)
  const signedIn = useAuthUsername() !== null
  const { data, isLoading } = useQuery(
    {
      ...dashboardUrlQueryOptions(),
      enabled: signedIn && client !== undefined,
    },
    client ?? noClient,
  )
  const base = serverBase(data?.effective_url)
  return { base, known: isLoading || isKnownAddress(base) }
}

// ref: 2b09296bde34
