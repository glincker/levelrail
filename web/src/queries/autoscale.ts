// /api/v1/apps/{name}/autoscale (internal/api/autoscale.go): a replica
// autoscaler policy with the live replica count and a history of decisions.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { batchState, useAppNames } from './appFanOut'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'

export type AutoscaleMetric =
  | 'cpu_percent'
  | 'memory_percent'
  | 'requests_per_replica'
  | `gauge:${string}`
  | `queue:${string}`

export type AutoscaleGaugeMetric = Extract<AutoscaleMetric, `gauge:${string}`>
export type AutoscaleBuiltinMetric = Exclude<
  AutoscaleMetric,
  AutoscaleGaugeMetric | AutoscaleQueueMetric
>

export type AutoscaleQueueMetric = Extract<AutoscaleMetric, `queue:${string}`>

export function isQueueMetric(
  metric: AutoscaleMetric,
): metric is AutoscaleQueueMetric {
  return metric.startsWith('queue:')
}

/** Narrows so callers can tell app gauges from the built-in metrics. */
export function isGaugeMetric(
  metric: AutoscaleMetric,
): metric is AutoscaleGaugeMetric {
  return metric.startsWith('gauge:')
}

export interface AutoscaleCondition {
  healthy: boolean
  reason: string
  message: string
}

export type AutoscaleDay = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'sat' | 'sun'

/** A window that raises the minimum replicas; no days means every day. */
export interface AutoscaleScheduleWindow {
  days?: AutoscaleDay[]
  start: string
  end: string
  timezone?: string
  min_replicas: number
}

export interface AutoscalePolicyFields {
  min_replicas: number
  max_replicas: number
  metric: AutoscaleMetric
  target: number
  scale_up_tolerance_pct: number
  scale_down_tolerance_pct: number
  scale_up_cooldown_secs: number
  scale_down_cooldown_secs: number
  stabilization_secs: number
  max_step_up: number
  max_step_down: number
  schedules?: AutoscaleScheduleWindow[]
}

export interface Autoscale extends AutoscalePolicyFields {
  app: string
  effective_min: number
  effective_max: number
  current: number
  desired: number
  value: number
  value_known: boolean
  blocked_by: string
  flaps_1h: number
  flapping: boolean
  last_scale_up?: string
  last_scale_down?: string
  evaluated_at?: string
  condition: AutoscaleCondition
}

export interface AutoscaleEvent {
  id: number
  kind: string
  current: number
  desired: number
  value: number
  reason: string
  blocked_by: string
  detail: string
  at: string
}

export const autoscaleKeys = {
  fleet: [...appKeys.all, 'fleet', 'autoscale'] as const,
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'autoscale'] as const,
  history: (appName: string) =>
    [...appKeys.detail(appName), 'autoscale-history'] as const,
}

function path(appName: string, suffix = ''): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/autoscale${suffix}`
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

/** A null result means the app has no policy yet, which is not an error. */
async function getAutoscale(
  appName: string,
  signal?: AbortSignal,
): Promise<Autoscale | null> {
  const res = await fetch(path(appName), { signal: readSignal(signal) })
  if (res.status === 404) return null
  if (!res.ok) return fail(res, 'autoscale request')
  return (await res.json()) as Autoscale
}

async function getFleetAutoscale(
  signal?: AbortSignal,
): Promise<Record<string, Autoscale>> {
  const body = await apiRequest<{ apps: Record<string, Autoscale> }>(
    '/api/v1/apps-autoscale',
    { fallbackMessage: 'autoscale request failed', signal },
  )
  return body.apps
}

async function putAutoscale(
  appName: string,
  body: AutoscalePolicyFields,
): Promise<Autoscale> {
  return apiRequest<Autoscale>(path(appName), {
    method: 'PUT',
    body,
    fallbackMessage: 'autoscale save failed',
  })
}

async function deleteAutoscale(appName: string): Promise<void> {
  const res = await fetch(path(appName), { method: 'DELETE' })
  if (!res.ok) return fail(res, 'autoscale removal')
}

async function getHistory(
  appName: string,
  signal?: AbortSignal,
): Promise<AutoscaleEvent[]> {
  const body = await apiRequest<{ events: AutoscaleEvent[] }>(
    path(appName, '/history?limit=20'),
    { fallbackMessage: 'autoscale history failed', signal },
  )
  return body.events
}

export function autoscaleQueryOptions(appName: string) {
  return queryOptions({
    queryKey: autoscaleKeys.detail(appName),
    queryFn: ({ signal }) => getAutoscale(appName, signal),
    refetchInterval: pollMs('steady'),
    retry: false,
  })
}

export function autoscaleHistoryQueryOptions(appName: string) {
  return queryOptions({
    queryKey: autoscaleKeys.history(appName),
    queryFn: ({ signal }) => getHistory(appName, signal),
    refetchInterval: pollMs('steady'),
    retry: false,
  })
}

export function useAutoscaleActions(appName: string) {
  const queryClient = useQueryClient()
  const refresh = () => {
    void queryClient.invalidateQueries({
      queryKey: autoscaleKeys.history(appName),
    })
    void queryClient.invalidateQueries({ queryKey: appKeys.detail(appName) })
    void queryClient.invalidateQueries({ queryKey: autoscaleKeys.fleet })
  }
  const save = useMutation<Autoscale, ApiError, AutoscalePolicyFields>({
    mutationFn: (body) => putAutoscale(appName, body),
    onSuccess: (policy) => {
      queryClient.setQueryData(autoscaleKeys.detail(appName), policy)
      refresh()
    },
  })
  const clear = useMutation<void, ApiError, void>({
    mutationFn: () => deleteAutoscale(appName),
    onSuccess: () => {
      queryClient.setQueryData(autoscaleKeys.detail(appName), null)
      refresh()
    },
  })
  return { save, clear }
}

export function atMaximum(policy: Autoscale): boolean {
  return policy.current >= policy.effective_max
}

export function lastScaleAt(policy: Autoscale): string | undefined {
  const times = [policy.last_scale_up, policy.last_scale_down].filter(
    (t): t is string => !!t,
  )
  return times.sort((a, b) => Date.parse(b) - Date.parse(a))[0]
}

// Only apps with a policy are returned, those at their maximum first.
export function useFleetAutoscale() {
  const { apps, names } = useAppNames()
  const fleet = useQuery({
    queryKey: autoscaleKeys.fleet,
    queryFn: ({ signal }) => getFleetAutoscale(signal),
    retry: false,
    staleTime: 60_000,
  })
  const policies = Object.entries(fleet.data ?? {})
    .map(([app, status]) => ({ ...status, app }))
    .sort(
      (a, b) =>
        Number(atMaximum(b)) - Number(atMaximum(a)) ||
        a.app.localeCompare(b.app),
    )
  return { apps, policies, state: batchState(fleet, names.length) }
}
