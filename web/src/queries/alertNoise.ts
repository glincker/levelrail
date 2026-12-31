// Query keys, fetchers and hooks for silences, maintenance windows and
// alert history (internal/api/alert_noise.go).

import { queryOptions, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'
import { alertRuleKeys } from './alerts'
import { useEnvironmentScope } from '../lib/environmentScope'
import { currentScope, withScope } from '../lib/scopeQuery'
import type {
  AlertHistoryEntry,
  AlertHistoryFilter,
  CreateSilenceRequest,
  MaintenanceWindow,
  Silence,
} from '../types/alertNoise'
import { topicPollMs } from '../lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export const alertNoiseKeys = {
  all: ['alert-noise'] as const,
  silences: (includeExpired: boolean) =>
    [...alertNoiseKeys.all, 'silences', includeExpired] as const,
  windows: () => [...alertNoiseKeys.all, 'windows'] as const,
  history: (filter: AlertHistoryFilter) =>
    [...alertNoiseKeys.all, 'history', filter] as const,
}

async function request<T>(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, init)
  if (res.status === 501) {
    throw new ApiError(501, 'alerting is not configured on this control plane')
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

function jsonInit(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function silencesQueryOptions(includeExpired: boolean) {
  return queryOptions({
    queryKey: alertNoiseKeys.silences(includeExpired),
    queryFn: ({ signal }) =>
      request<Silence[]>(
        `/api/v1/alert-silences${includeExpired ? '?include_expired=true' : ''}`,
        'list silences',
        { signal: readSignal(signal) },
      ),
  })
}

export function useSilences(includeExpired: boolean) {
  return useQuery(silencesQueryOptions(includeExpired))
}

export function useCreateSilence() {
  return useInvalidatingMutation({
    mutationFn: (req: CreateSilenceRequest) =>
      request<Silence>(
        '/api/v1/alert-silences',
        'create silence',
        jsonInit('POST', req),
      ),
    invalidate: () => [alertNoiseKeys.all],
  })
}

export function useExpireSilence() {
  return useInvalidatingMutation({
    mutationFn: (id: string) =>
      request<Silence>(
        `/api/v1/alert-silences/${encodeURIComponent(id)}`,
        'expire silence',
        { method: 'DELETE' },
      ),
    invalidate: () => [alertNoiseKeys.all],
  })
}

// POST /api/v1/apps/{name}/alerts/{id}/silence: the quick action.
export function useSilenceRule(appName: string) {
  return useInvalidatingMutation({
    mutationFn: ({ ruleId, duration }: { ruleId: string; duration: string }) =>
      request<Silence>(
        `/api/v1/apps/${encodeURIComponent(appName)}/alerts/${encodeURIComponent(ruleId)}/silence`,
        'silence alert rule',
        jsonInit('POST', { duration }),
      ),
    invalidate: () => [alertNoiseKeys.all, alertRuleKeys.all(appName)],
  })
}

export function maintenanceWindowsQueryOptions() {
  return queryOptions({
    queryKey: alertNoiseKeys.windows(),
    queryFn: ({ signal }) =>
      request<MaintenanceWindow[]>(
        '/api/v1/alert-maintenance-windows',
        'list maintenance windows',
        { signal: readSignal(signal) },
      ),
  })
}

export function useMaintenanceWindows() {
  return useQuery(maintenanceWindowsQueryOptions())
}

export function useSaveMaintenanceWindow() {
  return useInvalidatingMutation({
    meta: { errorToast: false },
    mutationFn: (w: MaintenanceWindow) =>
      request<MaintenanceWindow>(
        w.id
          ? `/api/v1/alert-maintenance-windows/${encodeURIComponent(w.id)}`
          : '/api/v1/alert-maintenance-windows',
        'save maintenance window',
        jsonInit(w.id ? 'PUT' : 'POST', w),
      ),
    invalidate: () => [alertNoiseKeys.windows()],
  })
}

export function useDeleteMaintenanceWindow() {
  return useInvalidatingMutation({
    mutationFn: (id: string) =>
      request<void>(
        `/api/v1/alert-maintenance-windows/${encodeURIComponent(id)}`,
        'delete maintenance window',
        { method: 'DELETE' },
      ),
    invalidate: () => [alertNoiseKeys.windows()],
  })
}

const HISTORY_PAGE_SIZE = 50

function useAlertHistoryRequest(filter: AlertHistoryFilter) {
  useEnvironmentScope()
  const scope = filter.scoped ? currentScope() : undefined
  const limit = filter.limit ?? HISTORY_PAGE_SIZE
  const path = filter.app
    ? `/api/v1/apps/${encodeURIComponent(filter.app)}/alert-history`
    : '/api/v1/alert-history'
  // before is exclusive: only entries strictly older than it come back.
  const fetchPage = (before?: string, signal?: AbortSignal) => {
    const params = new URLSearchParams()
    if (scope) withScope(params, scope)
    if (filter.outcome) params.set('outcome', filter.outcome)
    if (filter.event) params.set('event', filter.event)
    params.set('limit', String(limit))
    if (before) params.set('before', before)
    return request<AlertHistoryEntry[]>(
      `${path}?${params.toString()}`,
      'list alert history',
      { signal },
    )
  }
  return {
    queryKey: alertNoiseKeys.history({ ...filter, scope }),
    limit,
    fetchPage,
  }
}

export function useAlertHistory(filter: AlertHistoryFilter) {
  const { queryKey, fetchPage } = useAlertHistoryRequest(filter)
  return useQuery({
    queryKey,
    queryFn: ({ signal }) => fetchPage(undefined, signal),
    refetchInterval: () => topicPollMs('steady', 'inbox'),
  })
}

// Every loaded page refetches together, so polling leaves no gap between pages.
export function useAlertHistoryPages(filter: AlertHistoryFilter) {
  const { queryKey, limit, fetchPage } = useAlertHistoryRequest(filter)
  return useInfiniteQuery({
    queryKey: [...queryKey, 'pages'],
    queryFn: ({ pageParam, signal }) => fetchPage(pageParam, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) =>
      last.length < limit ? undefined : last[last.length - 1]?.at,
    refetchInterval: () => topicPollMs('steady', 'inbox'),
  })
}

export interface CalendarFeedStatus {
  active: boolean
  created_at?: string
}

export interface CalendarFeedCreated {
  path: string
  url: string
  created_at: string
}

const calendarFeedKey = ['calendar-feed'] as const

export function useCalendarFeed() {
  return useQuery(
    queryOptions({
      queryKey: calendarFeedKey,
      queryFn: ({ signal }) =>
        request<CalendarFeedStatus>(
          '/api/v1/calendar-feed',
          'load calendar feed',
          { signal: readSignal(signal) },
        ),
    }),
  )
}

export function useCreateCalendarFeed() {
  return useInvalidatingMutation({
    mutationFn: () =>
      request<CalendarFeedCreated>(
        '/api/v1/calendar-feed',
        'create calendar link',
        { method: 'POST' },
      ),
    invalidate: () => [calendarFeedKey],
  })
}

export function useRevokeCalendarFeed() {
  return useInvalidatingMutation({
    mutationFn: () =>
      request<undefined>('/api/v1/calendar-feed', 'revoke calendar link', {
        method: 'DELETE',
      }),
    invalidate: () => [calendarFeedKey],
  })
}

export interface AlertTestResult {
  rule_id: string
  outcome: 'delivered' | 'no_channel' | 'failed'
  reason?: string
  test: boolean
  // One entry per channel the test went to: the rule's own plus routed ones.
  targets?: AlertTestTarget[]
}

export interface AlertTestTarget {
  channel_id: string
  name: string
  outcome: 'delivered' | 'failed'
  reason?: string
}

export function useTestAlertRule(appName: string) {
  return useInvalidatingMutation({
    mutationFn: (ruleId: string) =>
      request<AlertTestResult>(
        `/api/v1/apps/${encodeURIComponent(appName)}/alerts/${encodeURIComponent(ruleId)}/test`,
        'send alert test',
        { method: 'POST' },
      ),
    invalidate: () => [],
  })
}
