// Query for delivery metrics (internal/api/delivery_metrics.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { getEnvironmentScope } from '../lib/environmentScope'
import { getProjectScope } from '../lib/projectScope'

export const DELIVERY_WINDOWS = ['7d', '30d', '90d'] as const
export type DeliveryWindow = (typeof DELIVERY_WINDOWS)[number]
export const DEFAULT_DELIVERY_WINDOW: DeliveryWindow = '30d'

export interface DeliveryMetric {
  value: number | null
  samples: number
  unknown_reason?:
    | 'no_finished_deploys'
    | 'not_enough_samples'
    | 'commit_time_unknown'
    | 'no_failures'
    | 'not_restored_yet'
    | 'window_too_short'
}

export interface DeliveryMetrics {
  truncated: boolean
  covered_since: string
  apps_in_scope: number
  deploy_frequency_per_day: DeliveryMetric
  lead_time_seconds: DeliveryMetric
  change_failure_rate: DeliveryMetric
  time_to_restore_seconds: DeliveryMetric
}

export function parseDeliveryWindow(raw: unknown): DeliveryWindow {
  return DELIVERY_WINDOWS.find((w) => w === raw) ?? DEFAULT_DELIVERY_WINDOW
}

async function fetchDeliveryMetrics(
  window: DeliveryWindow,
  project: string,
  environment: string,
  app?: string,
): Promise<DeliveryMetrics> {
  const params = new URLSearchParams({ window })
  // One app's figures take no project or environment narrowing.
  if (!app && project) params.set('project', project)
  if (!app && environment) params.set('environment', environment)
  const base = app
    ? `/api/v1/apps/${encodeURIComponent(app)}/delivery-metrics`
    : '/api/v1/delivery-metrics'
  const res = await fetch(`${base}?${params.toString()}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delivery metrics failed: ${res.status}`),
    )
  }
  return (await res.json()) as DeliveryMetrics
}

export function useDeliveryMetrics(window: DeliveryWindow, app?: string) {
  const project = getProjectScope()
  const environment = getEnvironmentScope()
  return useQuery({
    queryKey: ['delivery-metrics', window, { project, environment }, app ?? ''],
    queryFn: () => fetchDeliveryMetrics(window, project, environment, app),
  })
}

// ref: 6c06cf58edca
