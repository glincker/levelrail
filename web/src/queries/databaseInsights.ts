// Read-only database insight routes (internal/api/routes_database_insights.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { databaseKeys } from './databases'

export interface RestoreEstimate {
  database: string
  known: boolean
  median_seconds?: number
  samples: number
}

export interface BackupDay {
  date: string
  succeeded: number
  failed: number
  running: number
}

export const databaseInsightUrl = (name: string, rest: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}${rest}`

export function useRestoreEstimate(name: string) {
  return useQuery({
    queryKey: [...databaseKeys.detail(name), 'restore-estimate'],
    queryFn: ({ signal }) =>
      apiRequest<RestoreEstimate>(
        databaseInsightUrl(name, '/restore-estimate'),
        { fallbackMessage: 'fetch restore estimate failed', signal },
      ),
    retry: false,
  })
}

export function useBackupDays(name: string) {
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
  return useQuery({
    queryKey: [...databaseKeys.detail(name), 'backup-days', timezone],
    queryFn: ({ signal }) =>
      apiRequest<{ days: BackupDay[] }>(
        databaseInsightUrl(
          name,
          `/backup-days?timezone=${encodeURIComponent(timezone)}`,
        ),
        { fallbackMessage: 'fetch backup days failed', signal },
      ),
    retry: false,
  })
}
