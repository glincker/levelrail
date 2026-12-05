// Query for delivery metrics (internal/api/delivery_metrics.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
): Promise<DeliveryMetrics> {
  const res = await fetch(`/api/v1/delivery-metrics?window=${window}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delivery metrics failed: ${res.status}`),
    )
  }
  return (await res.json()) as DeliveryMetrics
}

export function useDeliveryMetrics(window: DeliveryWindow) {
  return useQuery({
    queryKey: ['delivery-metrics', window],
    queryFn: () => fetchDeliveryMetrics(window),
  })
}
