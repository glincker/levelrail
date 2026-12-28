// Wire types, fetchers and hooks for alert tuning (internal/api/alert_tuning.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { SilenceMatchers } from '../types/alertNoise'
import type { Comparator } from '../types/alerts'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type TuningFinding =
  | 'target_gone'
  | 'always_muted'
  | 'no_data'
  | 'no_channel'
  | 'flapping'
  | 'noisy'

export type TuningAction = 'set_limit' | 'end_mute' | 'remove'

export interface RuleLimit {
  threshold: number
  for_duration?: string
}

export interface TuningSuggestion extends RuleLimit {
  firings_now: number
  firings_then: number
  at_least?: boolean
}

export interface TuningRow {
  rule_id: string
  rule_name: string
  kind: string
  app?: string
  severity?: string
  finding: TuningFinding
  reason: string
  firings: number
  last_fired_at?: string
  metric?: string
  comparator?: Comparator
  current?: RuleLimit
  suggestion?: TuningSuggestion
  actions: TuningAction[]
  silence_id?: string
  silence_broad?: boolean
  testable?: boolean
}

export interface AlertTuning {
  days: number
  checked: number
  rows: TuningRow[]
}

export interface TuningChange {
  rule_id: string
  action: TuningAction
  old?: RuleLimit
  new?: RuleLimit
  silence_id?: string
  confirm_name?: string
}

export interface TuningResult {
  rule_id: string
  rule_name?: string
  app?: string
  action: TuningAction
  status:
    | 'applied'
    | 'would_apply'
    | 'changed'
    | 'refused'
    | 'not_found'
    | 'invalid'
    | 'failed'
  message?: string
  old?: RuleLimit
  new?: RuleLimit
}

export interface BacktestRun extends RuleLimit {
  count: number
  firings: { at: string; until?: string; peak: number }[]
}

export interface Backtest {
  rule_id: string
  days: number
  testable: boolean
  reason?: string
  at_least?: boolean
  from: string
  to: string
  metric?: string
  comparator?: Comparator
  current?: BacktestRun
  candidate?: BacktestRun
  points?: { at: string; value: number }[]
}

export interface SilencePreview {
  rules: number
  needs_root: boolean
  allowed: boolean
  reason?: string
}

const TUNING_STALE_MS = 5 * 60_000

export const alertTuningKeys = {
  all: ['alert-tuning'] as const,
  list: () => [...alertTuningKeys.all, 'list'] as const,
  backtest: (app: string, ruleId: string, limit: RuleLimit | null) =>
    [...alertTuningKeys.all, 'backtest', app, ruleId, limit] as const,
  silencePreview: (query: string) =>
    [...alertTuningKeys.all, 'silence-preview', query] as const,
}

async function request<T>(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useAlertTuning() {
  return useQuery({
    queryKey: alertTuningKeys.list(),
    queryFn: async ({ signal }): Promise<AlertTuning> => {
      const body = await request<Partial<AlertTuning>>(
        '/api/v1/alert-history/tuning',
        'check alert rules',
        { signal: readSignal(signal) },
      )
      return {
        days: body.days ?? 7,
        checked: body.checked ?? 0,
        rows: body.rows ?? [],
      }
    },
    // Each check replays past data, so the badge does not ask again on every visit.
    staleTime: TUNING_STALE_MS,
  })
}

export function useApplyTuning() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (items: TuningChange[]) =>
      request<{ applied: number; results: TuningResult[] }>(
        '/api/v1/alert-history/tuning/apply',
        'apply alert changes',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ items }),
        },
      ),
    invalidate: [alertTuningKeys.all, ['alert-noise'], ['apps']],
  })
}

/** Replays a saved rule over past readings; limit null means there is nothing to test yet. */
export function useBacktest(
  app: string,
  ruleId: string,
  limit: RuleLimit | null,
) {
  return useQuery({
    queryKey: alertTuningKeys.backtest(app, ruleId, limit),
    queryFn: ({ signal }) => {
      const params = new URLSearchParams({
        threshold: String(limit?.threshold ?? 0),
        for: limit?.for_duration ?? '',
      })
      return request<Backtest>(
        `/api/v1/apps/${encodeURIComponent(app)}/alerts/${encodeURIComponent(ruleId)}/backtest?${params.toString()}`,
        'test alert rule',
        { signal: readSignal(signal) },
      )
    },
    enabled: limit !== null && app !== '',
    staleTime: TUNING_STALE_MS,
  })
}

export function silencePreviewQuery(m: SilenceMatchers): string {
  const params = new URLSearchParams()
  const add = (name: string, values: string[] | undefined) => {
    for (const v of values ?? []) params.append(name, v)
  }
  add('app', m.apps)
  add('rule', m.rule_ids)
  add('node', m.nodes)
  add('kind', m.kinds)
  add('severity', m.severities)
  add('metric', m.metrics)
  return params.toString()
}

/** Asks what a silence would cover; query comes from silencePreviewQuery. */
export function useSilencePreview(query: string, enabled: boolean) {
  return useQuery({
    queryKey: alertTuningKeys.silencePreview(query),
    queryFn: ({ signal }) =>
      request<SilencePreview>(
        `/api/v1/alert-silences/preview?${query}`,
        'preview silence',
        { signal: readSignal(signal) },
      ),
    enabled: enabled && query !== '',
  })
}

// ref: 57d6c5f98d84
