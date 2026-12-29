import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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
    queryFn: async ({ signal }): Promise<SupplyChainSearchResult> => {
      const params = new URLSearchParams({ q: term?.q ?? '' })
      if (term?.version) params.set('version', term.version)
      return apiRequest<SupplyChainSearchResult>(
        `/api/v1/supply-chain/search?${params}`,
        { fallbackMessage: 'package search failed', signal },
      )
    },
  })
}

// ref: b8504331f431
