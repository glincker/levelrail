// The root of the built-in CA for internal names, /api/v1/tls/internal-ca.
import { queryOptions } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { getJSON } from './tlsLibrary'

export interface InternalCa {
  pem: string
  fingerprint_sha256: string
  subject: string
  not_after: string
  hosts: string[] | null
}

export function internalCaQueryOptions() {
  return queryOptions({
    queryKey: ['tls-internal-ca'] as const,
    queryFn: () =>
      getJSON<InternalCa>('/api/v1/tls/internal-ca', 'fetch internal CA'),
    // 404 means no internal name was served yet, which retrying cannot change.
    retry: (count, error: Error) =>
      count < 2 && !(error instanceof ApiError && error.status < 500),
    staleTime: 60_000,
  })
}

// ref: d6c37dfa6ddc
