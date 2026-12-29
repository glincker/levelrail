import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'

export type StuckKind = 'app' | 'database' | 'domain' | 'node'

export type StuckActionType =
  'fix' | 'recheck' | 'logs' | 'retry_deploy' | 'link'

export interface StuckAction {
  type: StuckActionType
  label: string
  fix_id?: string
  href?: string
}

export interface StuckCause {
  code: string
  title: string
  explanation: string
  confidence: 'high' | 'medium'
  evidence: string[]
  actions: StuckAction[]
  // Set when the server classified why a database container stopped.
  cause_kind?: string
}

export interface StuckCondition {
  type: string
  status: string
  reason: string
  message?: string
  since: string
}

// Matches internal/stuck's Report.
export interface StuckReport {
  kind: StuckKind
  name: string
  ready: boolean
  stuck: boolean
  not_ready_since?: string
  not_ready_seconds: number
  threshold_seconds: number
  timeline: StuckCondition[]
  causes: StuckCause[]
}

export const stuckKeys = {
  detail: (kind: StuckKind, name: string) => ['stuck', kind, name] as const,
}

export async function fetchStuck(
  kind: StuckKind,
  name: string,
  signal?: AbortSignal,
): Promise<StuckReport> {
  return apiRequest<StuckReport>(
    `/api/v1/diagnose/${kind}/${encodeURIComponent(name)}`,
    { fallbackMessage: 'fetch diagnosis failed', signal },
  )
}

export function stuckQueryOptions(kind: StuckKind, name: string) {
  return queryOptions({
    queryKey: stuckKeys.detail(kind, name),
    queryFn: ({ signal }) => fetchStuck(kind, name, signal),
    refetchInterval: pollMs('steady'),
  })
}

export function useStuck(kind: StuckKind, name: string) {
  return useQuery(stuckQueryOptions(kind, name))
}
