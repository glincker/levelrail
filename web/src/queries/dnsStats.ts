// Internal DNS lookup counters per app: internal/api/dns_queries.go.
import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface DnsCounters {
  app: string
  queries: number
  nxdomain: number
  refused: number
}

export interface DnsStats {
  enabled: boolean
  privacy: string
  apps: DnsCounters[] | null
  total: DnsCounters
}

export function useDnsStats() {
  return useQuery<DnsStats, ApiError>({
    queryKey: ['dns', 'stats'],
    refetchInterval: 30_000,
    queryFn: async ({ signal }) => {
      return apiRequest<DnsStats>('/api/v1/dns/stats', {
        fallbackMessage: 'load DNS lookups failed',
        signal,
      })
    },
  })
}

// ref: d1f8c4f85e0f
