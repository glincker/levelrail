// /api/v1/apps/{name}/sleep (internal/api/app_sleep.go): stop an idle app and
// wake it on the next request.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useQuery,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export type SleepMode = 'deep' | 'nap'
export type WakingScreen = 'auto' | 'never' | 'always'

export interface AppSleep {
  enabled: boolean
  idle_minutes: number
  sleeping: boolean
  // When the app went to sleep, set only while it is asleep.
  since?: string
  // Set while nothing may wake the sleeping app.
  wake_hold?: WakeHold
  hold_requests: boolean
  hold_page_loads: boolean
  // Absent on older servers.
  waking_screen?: WakingScreen
  mode: SleepMode
  eligible: boolean
  blockers: SleepIssue[]
  warnings: SleepIssue[]
  settings: SleepSettings
  port_wake: SleepPortWake
  activity: SleepActivity
  // Null until the app has recorded wakes.
  cold_start_ms_p50: number | null
  // Absent while asleep or off.
  awake_since?: string
  // Measured before the last sleep; null means unknown.
  measured_memory_bytes: number | null
  measured_cpu_percent: number | null
  savings_7d: SleepSavings
  savings_30d: SleepSavings
  // Only on the suggestion query, for an idle app that can sleep.
  suggestion?: SleepSuggestion
  wake_timing: WakeTiming
  // How long the proxy holds a request while the app wakes; absent on older servers.
  wake_budget_ms?: number
  idle_limits: IdleLimits
}

export interface WakeHold {
  code: string
  detail: string
}

/** SleepSavings is measured use times asleep time; a null figure is unknown. */
export interface SleepSavings {
  asleep_seconds: number
  measured_seconds: number
  memory_gib_hours: number | null
  cpu_core_hours: number | null
}

export interface SleepSuggestion {
  window_seconds: number
  memory_bytes: number
  idle_minutes: number
}

/** WakeTiming summarises recent wakes in ms; every figure is absent while samples is 0. */
export interface WakeTiming {
  samples: number
  ready_last_ms?: number
  ready_p50_ms?: number
  app_ready_p50_ms?: number
  route_p50_ms?: number
  ready_p95_ms?: number
  released_last_ms?: number
  released_p50_ms?: number
  released_p95_ms?: number
}

export interface IdleLimits {
  min_minutes: number
  max_minutes: number
  default_minutes: number
}

export type SleepFixKind =
  | 'enable_port_wake'
  | 'remove_pinned_port'
  | 'set_hold_requests'
  | 'attach_domain'

export interface SleepFix {
  kind: SleepFixKind
  label: string
  method: string
  path: string
  body?: unknown
}

export interface SleepIssue {
  code: string
  title: string
  detail: string
  fix?: SleepFix
}

export interface SleepSettings {
  idle_minutes: number
  hold_requests: boolean
  hold_page_loads: boolean
  waking_screen?: WakingScreen
  mode: SleepMode
  ignore_paths: string[]
  port_wake: boolean
}

export interface SleepPortWake {
  supported: boolean
  active: boolean
  ports: number[]
}

export interface SleepActivity {
  last_request_at?: string
  last_network_activity_at?: string
  open_connections: number
  idle_for_seconds: number
  will_sleep_at?: string
  // What is stopping sleep right now, such as a linked app's traffic.
  held_by?: string
}

export interface SleepUpdate {
  idle_minutes: number
  hold_requests?: boolean
  hold_page_loads?: boolean
  waking_screen?: WakingScreen
  mode?: SleepMode
  ignore_paths?: string[]
  port_wake?: boolean
}

export const appSleepKeys = {
  detail: (appName: string) => [...appKeys.detail(appName), 'sleep'] as const,
}

function request(
  appName: string,
  method: string,
  suffix: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<AppSleep> {
  return apiRequest<AppSleep>(
    `/api/v1/apps/${encodeURIComponent(appName)}/sleep${suffix}`,
    { method, body, fallbackMessage: 'sleep request failed', signal },
  )
}

const API_PREFIX = '/api/v1'

function runFix(fix: SleepFix): Promise<unknown> {
  const path = fix.path.startsWith('/') ? fix.path : `/${fix.path}`
  return send(
    path.startsWith(API_PREFIX) ? path : `${API_PREFIX}${path}`,
    fix.method,
    fix.body,
  )
}

async function send(
  path: string,
  method: string,
  body?: unknown,
): Promise<unknown> {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `sleep fix failed: ${res.status}`),
    )
  }
  return res.status === 204 ? null : res.json().catch(() => null)
}

export function appSleepQueryOptions(appName: string) {
  return queryOptions({
    queryKey: appSleepKeys.detail(appName),
    queryFn: ({ signal }) => request(appName, 'GET', '', undefined, signal),
  })
}

const SUGGESTION_STALE_MS = 5 * 60_000

/** useSleepSuggestion asks whether this app sat idle long enough to propose sleep. */
export function useSleepSuggestion(appName: string): SleepSuggestion | null {
  const { data } = useQuery({
    queryKey: [...appSleepKeys.detail(appName), 'suggestion'],
    queryFn: ({ signal }) =>
      request(appName, 'GET', '?include=suggestion', undefined, signal),
    staleTime: SUGGESTION_STALE_MS,
    retry: false,
  })
  return data && !data.enabled ? (data.suggestion ?? null) : null
}

export function useAppSleep(appName: string) {
  return useSuspenseQuery(appSleepQueryOptions(appName))
}

export function useAppSleepActions(appName: string) {
  const queryClient = useQueryClient()
  const onSuccess = (result: AppSleep) => {
    queryClient.setQueryData(appSleepKeys.detail(appName), result)
    void queryClient.invalidateQueries({
      queryKey: [...appSleepKeys.detail(appName), 'suggestion'],
    })
    void queryClient.invalidateQueries({
      queryKey: [...appKeys.detail(appName), 'sleep-history'],
    })
    void queryClient.invalidateQueries({
      queryKey: appKeys.detail(appName),
      exact: true,
    })
  }
  const refetchEligibility = () =>
    queryClient.invalidateQueries({ queryKey: appSleepKeys.detail(appName) })
  const setIdle = useMutation<AppSleep, ApiError, SleepUpdate>({
    mutationFn: (body) => request(appName, 'PUT', '', body),
    onSuccess,
    onError: refetchEligibility,
  })
  const applyFix = useMutation<unknown, ApiError, SleepFix>({
    mutationFn: runFix,
    onSettled: refetchEligibility,
  })
  const wake = useMutation<AppSleep, ApiError, void>({
    mutationFn: () => request(appName, 'POST', '/wake'),
    onSuccess,
  })
  const sleepNow = useMutation<AppSleep, ApiError, void>({
    mutationFn: () => request(appName, 'POST', '/now'),
    onSuccess,
  })
  return { setIdle, wake, sleepNow, applyFix }
}

/** useAppAsleep reports whether the app is asleep, without suspending or failing the page. */
export function useAppAsleep(appName: string): boolean {
  const { data } = useQuery({
    ...appSleepQueryOptions(appName),
    staleTime: 15_000,
    retry: false,
  })
  return data?.sleeping ?? false
}

/** useAppWakeHold returns why the sleeping app cannot wake now, or undefined. */
export function useAppWakeHold(appName: string): WakeHold | undefined {
  const { data } = useQuery({
    ...appSleepQueryOptions(appName),
    staleTime: 15_000,
    retry: false,
  })
  return data?.sleeping ? data.wake_hold : undefined
}

/** useAppSleepSince returns the epoch ms the app went to sleep, or undefined while awake. */
export function useAppSleepSince(appName: string): number | undefined {
  const { data } = useQuery({
    ...appSleepQueryOptions(appName),
    staleTime: 15_000,
    retry: false,
  })
  if (!data?.sleeping || !data.since) {
    return undefined
  }
  const ms = Date.parse(data.since)
  return Number.isNaN(ms) ? undefined : ms
}
