import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { UpgradeSupport } from '../types/databaseUpgrades'
import { databaseKeys } from './databases'
import { readSignal } from '../lib/apiRequest'

export interface DatabaseUpgradeSummaryItem {
  database: string
  engine: string
  version: string
  support: UpgradeSupport
  eol?: string
  security: boolean
  available: number
  active_state?: string
}

export interface DatabaseUpgradeSummary {
  items: DatabaseUpgradeSummaryItem[]
  security_count: number
  eol_count: number
}

export function useDatabaseUpgradeSummary() {
  return useQuery({
    queryKey: [...databaseKeys.all, 'upgrade-summary'],
    queryFn: async ({ signal }): Promise<DatabaseUpgradeSummary> => {
      const res = await fetch('/api/v1/databases/upgrade-summary', {
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'could not load database upgrades'),
        )
      }
      return (await res.json()) as DatabaseUpgradeSummary
    },
    staleTime: 60_000,
    retry: false,
  })
}
