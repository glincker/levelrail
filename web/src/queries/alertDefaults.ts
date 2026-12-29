// Default alerts seeded on first boot (internal/api/alert_defaults.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface DefaultAlert {
  id: string
  name: string
  kind: string
  severity: string
  enabled: boolean
  firing: boolean
  lead_time?: string
  // Set by the list: covers user rules of the same kind, not only this default.
  kind_enabled?: boolean
  kind_notified?: boolean
}

export const defaultAlertKeys = {
  all: ['alert-defaults'] as const,
}

async function request<T>(url: string, what: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function defaultAlertsQueryOptions() {
  return queryOptions({
    queryKey: defaultAlertKeys.all,
    queryFn: ({ signal }) =>
      request<DefaultAlert[]>(
        '/api/v1/alert-defaults',
        'Loading default alerts',
        { signal: readSignal(signal) },
      ),
  })
}

export function useDefaultAlerts() {
  return useQuery(defaultAlertsQueryOptions())
}

export function useSetDefaultAlertEnabled() {
  return useApiMutation({
    fn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      request<DefaultAlert>(
        `/api/v1/alert-defaults/${encodeURIComponent(id)}`,
        'Updating default alert',
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enabled }),
        },
      ),
    invalidate: [defaultAlertKeys.all],
  })
}

export function useResetDefaultAlerts() {
  return useApiMutation({
    fn: () =>
      request<DefaultAlert[]>(
        '/api/v1/alert-defaults/reset',
        'Resetting default alerts',
        { method: 'POST' },
      ),
    invalidate: [defaultAlertKeys.all],
  })
}

export function useDigestPreview(enabled: boolean) {
  return useQuery({
    queryKey: [...defaultAlertKeys.all, 'digest-preview'],
    enabled,
    staleTime: 0,
    queryFn: ({ signal }) =>
      request<{ subject: string; text: string }>(
        '/api/v1/alert-defaults/digest-preview',
        'Loading the digest preview',
        { signal: readSignal(signal) },
      ),
  })
}

export interface DefaultAlertSettings {
  enabled: boolean
  crashloop_restarts: number
  error_rate_percent: number
  digest_schedule: string
}

export const DIGEST_ON_SCHEDULE = 'mon@08'

const settingsKey = [...defaultAlertKeys.all, 'settings'] as const

export function useDefaultAlertSettings() {
  return useQuery({
    queryKey: settingsKey,
    queryFn: ({ signal }) =>
      request<DefaultAlertSettings>(
        '/api/v1/alert-defaults/settings',
        'Loading default alert settings',
        { signal: readSignal(signal) },
      ),
  })
}

export function useUpdateDefaultAlertSettings() {
  return useApiMutation({
    fn: (patch: Partial<DefaultAlertSettings>) =>
      request<DefaultAlertSettings>(
        '/api/v1/alert-defaults/settings',
        'Updating default alert settings',
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(patch),
        },
      ),
    invalidate: [defaultAlertKeys.all],
  })
}
