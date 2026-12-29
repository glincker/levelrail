// security.txt and app link files of one app domain
// (internal/api/domain_wellknown.go).

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export const WELL_KNOWN_KINDS = [
  'security.txt',
  'apple-app-site-association',
  'assetlinks.json',
] as const

export type WellKnownKind = (typeof WELL_KNOWN_KINDS)[number]

export interface DomainWellKnownFile {
  kind: WellKnownKind
  content: string
  url: string
  updated_at: string
  expires_at?: string
  expired?: boolean
}

export interface DomainWellKnown {
  domain: string
  max_bytes: number
  files: DomainWellKnownFile[]
}

export const domainWellKnownKeys = {
  detail: (appName: string, domain: string) =>
    ['apps', appName, 'domains', domain, 'well-known'] as const,
}

function wellKnownPath(appName: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}/well-known`
}

export function useDomainWellKnown(appName: string, domain: string) {
  return useQuery({
    queryKey: domainWellKnownKeys.detail(appName, domain),
    queryFn: ({ signal }) =>
      apiRequest<DomainWellKnown>(wellKnownPath(appName, domain), {
        fallbackMessage: 'fetch domain files failed',
        signal,
      }),
    enabled: domain.length > 0,
    staleTime: 30_000,
  })
}

// content null removes the file.
export function useSaveDomainWellKnown(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useApiMutation<
    DomainWellKnown,
    { kind: WellKnownKind; content: string | null },
    ApiError
  >({
    fn: ({ kind, content }) =>
      apiRequest<DomainWellKnown>(
        `${wellKnownPath(appName, domain)}/${encodeURIComponent(kind)}`,
        content === null
          ? { method: 'DELETE', fallbackMessage: 'remove domain file failed' }
          : {
              method: 'PUT',
              body: { content },
              fallbackMessage: 'save domain file failed',
            },
      ),
    invalidate: [],
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainWellKnownKeys.detail(appName, domain),
        updated,
      )
    },
  })
}

// ref: 975724038b8b
