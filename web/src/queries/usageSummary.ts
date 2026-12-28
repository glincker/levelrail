// GET /api/v1/usage/summary (internal/api/usage_summary.go): database
// CPU and memory readings, local volume sizes and stored backup bytes.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useEnvironmentScope } from '../lib/environmentScope'
import {
  currentScope,
  scopeKey,
  scopeUrl,
  type ScopeParams,
} from '../lib/scopeQuery'

export interface DatabaseUsage {
  name: string
  cpu_percent?: number
  memory_usage_bytes?: number
  memory_limit_bytes?: number
}

export interface VolumeUsageItem {
  name: string
  owner_kind: 'app' | 'database' | 'other'
  owner?: string
  size_bytes?: number
}

export interface BackupUsageItem {
  kind: 'app' | 'database'
  name: string
  count: number
  bytes: number
}

export interface UsageSummary {
  local_cpu_cores: number
  databases: DatabaseUsage[]
  volumes: {
    scope: string
    total_bytes: number
    unknown_count: number
    items: VolumeUsageItem[]
    not_configured?: boolean
  }
  backups: {
    total_bytes: number
    count: number
    items: BackupUsageItem[]
  }
}

export const usageSummaryKeys = {
  all: ['usage', 'summary'] as const,
}

export async function fetchUsageSummary(
  scope: ScopeParams = currentScope(),
  signal?: AbortSignal,
): Promise<UsageSummary> {
  return apiRequest<UsageSummary>(scopeUrl('/api/v1/usage/summary', scope), {
    fallbackMessage: 'fetch usage summary failed',
    signal,
  })
}

export function usageSummaryQueryOptions() {
  const scope = currentScope()
  return queryOptions({
    queryKey: [...usageSummaryKeys.all, ...scopeKey(scope)] as const,
    queryFn: ({ signal }) => fetchUsageSummary(scope, signal),
  })
}

const POLL_INTERVAL_MS = 60_000

// refetchIntervalInBackground stays false: a hidden tab does not poll.
export function useUsageSummary() {
  useEnvironmentScope()
  return useQuery({
    ...usageSummaryQueryOptions(),
    retry: false,
    refetchInterval: POLL_INTERVAL_MS,
    refetchIntervalInBackground: false,
  })
}
