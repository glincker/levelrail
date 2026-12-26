import { useQueries } from '@tanstack/react-query'
import type { DeployAttempt } from '../types/deployAttempt'
import { deployAttemptsQueryOptions } from './deployAttempts'
import { fetchDeployAttemptsCoalesced } from './deployAttemptsBatch'

export function useFleetDeploys(names: string[]) {
  const results = useQueries({
    queries: names.map((n) => ({
      ...deployAttemptsQueryOptions(n),
      queryFn: (): Promise<DeployAttempt[]> => fetchDeployAttemptsCoalesced(n),
      staleTime: 30_000,
      retry: false,
    })),
  })
  const byApp: Record<string, DeployAttempt[] | undefined> = {}
  names.forEach((n, i) => {
    byApp[n] = results[i]?.data
  })
  return {
    byApp,
    error: results.find((r) => r.isError && r.data === undefined)?.error,
    refetch: () => {
      for (const r of results) if (r.isError) void r.refetch()
    },
    isPending: names.length > 0 && results.every((r) => r.isPending),
  }
}
