import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface SupplyChainSearchMatch {
  app: string
  deployment_id: string
  package?: string
  version?: string
  type?: string
  fixed_versions: string[]
  advisories: { id: string; severity?: string; fixed_version?: string }[]
}

export type UnsearchedReason =
  | 'no_sbom'
  | 'pending_index'
  | 'not_scanned'
  | 'partial_scan'
  | 'truncated_index'
  | 'unindexable_sbom'

export interface SupplyChainSearchResult {
  query: string
  kind: string
  matches: SupplyChainSearchMatch[]
  truncated: boolean
  limit: number
  coverage: {
    running_apps: number
    searched_apps: number
    unsearched_total: number
    unsearched: { app: string; reason: UnsearchedReason }[]
  }
}

export interface SupplyChainSearchTerm {
  q: string
  version: string
}

export function supplyChainSearchQueryOptions(
  term: SupplyChainSearchTerm | null,
) {
  return queryOptions({
    queryKey: ['supply-chain', 'search', term] as const,
    enabled: term !== null,
    queryFn: async (): Promise<SupplyChainSearchResult> => {
      const params = new URLSearchParams({ q: term?.q ?? '' })
      if (term?.version) params.set('version', term.version)
      const res = await fetch(`/api/v1/supply-chain/search?${params}`)
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `package search failed: ${res.status}`),
        )
      }
      return (await res.json()) as SupplyChainSearchResult
    },
  })
}

// ref: b8504331f431
