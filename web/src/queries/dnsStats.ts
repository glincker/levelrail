// Internal DNS lookup counters per app: internal/api/dns_queries.go.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
    queryFn: async () => {
      const res = await fetch('/api/v1/dns/stats')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `load DNS lookups failed: ${res.status}`),
        )
      }
      return (await res.json()) as DnsStats
    },
  })
}

// ref: d1f8c4f85e0f
