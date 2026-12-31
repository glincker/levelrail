// Query for deploy failure reasons (internal/api/delivery_failures.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { DeliveryWindow } from './deliveryMetrics'

export interface DeliveryFailureReason {
  code: string
  count: number
  last_at: string
}

export interface DeliveryFailures {
  total: number
  truncated: boolean
  reasons: DeliveryFailureReason[]
}

export function useDeliveryFailures(app: string, window: DeliveryWindow) {
  return useQuery({
    queryKey: ['delivery-failures', app, window],
    queryFn: ({ signal }) =>
      apiRequest<DeliveryFailures>(
        `/api/v1/apps/${encodeURIComponent(app)}/delivery-failures?window=${window}`,
        { fallbackMessage: 'delivery failures failed', signal },
      ),
  })
}
