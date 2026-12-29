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
    queryFn: ({ signal }) =>
      apiRequest<T>(path, { fallbackMessage: `${key} summary`, signal }),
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

export interface SeverityCounts {
  critical: number
  high: number
  medium: number
  low: number
  unknown: number
}

export interface SecurityFindings {
  apps: number
  apps_with_findings: number
  vulnerabilities: SeverityCounts
  secrets: number
  truncated: boolean
  top: { app: string; vulnerabilities: SeverityCounts; secrets: number }[]
  generated_at: string
}

export interface ExpiringCerts {
  window_days: number
  total: number
  items: {
    domain: string
    not_after: string
    days_left: number
    status: string
    renewal: string
    apps: string[]
  }[]
  generated_at: string
}

export interface BackupsFleet {
  runs: {
    id: string
    kind: string
    resource: string
    status: string
    started_at: string
    finished_at?: string
    size_bytes: number
  }[]
  succeeded: number
  failed: number
  running: number
  restore: {
    resources: number
    passed: number
    failed: number
    running: number
    last_at?: string
    last_status?: string
  }
  restore_available: boolean
  generated_at: string
}

interface CloudResourceCounts {
  ebs_volumes: number | null
  ebs_snapshots: number | null
  rds_clusters: number | null
  elasticache_clusters: number | null
  idle: number | null
  resource_groups: number | null
  machines: number | null
  disks: number | null
  databases: number | null
  running?: number | null
}

export interface CloudResources {
  accounts: {
    id: string
    provider: string
    name: string
    region?: string
    supported: boolean
    resources: CloudResourceCounts | null
    regions?: {
      region: string
      resources: CloudResourceCounts | null
      error?: string
    }[]
    error?: string
  }[]
  truncated: boolean
  generated_at: string
}

const BACKUP_RUNS_LIMIT =
  Number(import.meta.env.VITE_BACKUP_RUNS_WIDGET_LIMIT) || 8

export const useSecurityFindings = () =>
  useSummary<SecurityFindings>('findings', '/api/v1/security/findings')
export const useCloudResources = () =>
  useSummary<CloudResources>('cloud-resources', '/api/v1/cloud/resources')
export const useExpiringCerts = () =>
  useSummary<ExpiringCerts>('certs', '/api/v1/security/certificates/expiring')
export const useBackupsFleet = () =>
  useSummary<BackupsFleet>(
    'backup-runs',
    `/api/v1/backups/fleet?limit=${BACKUP_RUNS_LIMIT}`,
  )
