// The alert coverage grid (internal/api/alert_coverage.go) and its one click enable.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import { alertRuleKeys, createAlertRule } from './alerts'
import type { AlertRuleKind, CreateAlertRuleRequest } from '../types/alerts'

export type CoverageState = 'covered' | 'silent' | 'off' | 'na'

export interface AlertCoverageCell {
  failure: string
  state: CoverageState
  kind?: AlertRuleKind
  default_rule_id?: string
  reason?: 'no_volume' | 'no_schedule' | 'unsupported' | 'defaults_off'
}

export interface AlertCoverageRow {
  type: 'app' | 'database'
  name: string
  cells: AlertCoverageCell[]
}

export interface AlertCoverage {
  failures: string[]
  rows: AlertCoverageRow[]
  silent: number
  off: number
}

export const alertCoverageKeys = { all: ['alert-coverage'] as const }

export function alertCoverageQueryOptions() {
  return queryOptions({
    queryKey: alertCoverageKeys.all,
    queryFn: ({ signal }) =>
      apiRequest<AlertCoverage>('/api/v1/alert-coverage', {
        signal: readSignal(signal),
        fallbackMessage: 'loading alert coverage failed',
      }),
  })
}

export function useAlertCoverage() {
  return useQuery(alertCoverageQueryOptions())
}

export interface EnableCoverage {
  row: AlertCoverageRow
  cell: AlertCoverageCell
  channelId: string
}

function appRule(
  kind: AlertRuleKind,
  name: string,
  channelId: string,
): CreateAlertRuleRequest {
  const rule: CreateAlertRuleRequest = {
    name,
    kind,
    channel_id: channelId,
    enabled: true,
    severity: kind === 'deploy_failed' ? 'warning' : 'critical',
  }
  return kind === 'crashloop'
    ? { ...rule, restart_count_threshold: 3, restart_window: '10m' }
    : rule
}

// Apps get their own rule. Databases share the built-in rule, so it is switched
// on and routed to the channel. Both use the existing write endpoints.
async function enableCoverage({ row, cell, channelId }: EnableCoverage) {
  if (!cell.kind) return
  if (row.type === 'app') {
    await createAlertRule(
      row.name,
      appRule(cell.kind, `${row.name} ${cell.failure}`, channelId),
    )
    return
  }
  if (!cell.default_rule_id) return
  await apiRequest(
    `/api/v1/alert-defaults/${encodeURIComponent(cell.default_rule_id)}`,
    {
      method: 'PUT',
      body: { enabled: true },
      fallbackMessage: 'enabling the default alert failed',
    },
  )
  await apiRequest('/api/v1/alert-routes', {
    method: 'POST',
    body: {
      name: `coverage ${cell.kind}`,
      kind: cell.kind,
      channel_id: channelId,
    },
    fallbackMessage: 'creating the alert route failed',
  })
}

export function useEnableCoverage() {
  return useApiMutation({
    fn: enableCoverage,
    invalidate: (vars) => [
      alertCoverageKeys.all,
      alertRuleKeys.list(vars.row.name),
      ['alert-defaults'],
      ['alert-routes'],
    ],
    invalidateOnError: [alertCoverageKeys.all],
    meta: { errorToast: false },
  })
}

// ref: acf8d4365beb
