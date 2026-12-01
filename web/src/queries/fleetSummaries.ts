// Read-only fleet summaries for the dashboard widgets; one small endpoint each.
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

const REFRESH_MS = Number(import.meta.env.VITE_FLEET_WIDGET_REFRESH_MS) || 30000

export interface BackupsSummary {
  total: number
  protected: number
  unprotected: number
  failing: number
  never_ran: number
  unverified: number
  last_success_at?: string
  last_failure_at?: string
  oldest_latest_backup_at?: string
  oldest_latest_age_seconds: number
  last_drill_at?: string
  last_drill_status?: string
}

export interface SecuritySummary {
  score: number
  grade: string
  counts: {
    critical: number
    high: number
    medium: number
    low: number
    unknown: number
    passing: number
    recommended: number
  }
  exposure?: { attention: number; docker_api: number }
  policy: {
    approval_scope: string
    new_device_approval: boolean
    max_token_lifetime_days: number
    disable_unused_days: number
  }
}

export interface SloSummaryApp {
  app: string
  firing: boolean
  page: boolean
  max_burn: number
  objective: string
  target: number
}

export interface SloSummary {
  rules: number
  apps: number
  firing: number
  paging: number
  healthy: number
  worst: SloSummaryApp[]
}

export interface CloudSummaryAccount {
  id: string
  provider: string
  label: string
  status: string
  last_verified_at?: string
}

export interface CloudSummary {
  total: number
  providers: {
    provider: string
    accounts: number
    by_status: Record<string, number>
  }[]
  accounts: CloudSummaryAccount[]
}

function useSummary<T>(key: string, path: string) {
  return useQuery({
    queryKey: ['fleet-summary', key],
    retry: false,
    refetchInterval: REFRESH_MS,
    queryFn: () => apiRequest<T>(path, { fallbackMessage: `${key} summary` }),
  })
}

export const useBackupsSummary = () =>
  useSummary<BackupsSummary>('backups', '/api/v1/backups/summary')
export const useSecuritySummary = () =>
  useSummary<SecuritySummary>('security', '/api/v1/security/summary')
export const useSloSummary = () =>
  useSummary<SloSummary>('slo', '/api/v1/slo/summary')
export const useCloudSummary = () =>
  useSummary<CloudSummary>('cloud', '/api/v1/cloud/summary')
