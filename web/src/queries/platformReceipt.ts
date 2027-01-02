// GET /api/v1/platform-receipt (internal/api/platform_receipt.go).

import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export type ReceiptStatus = 'measured' | 'at_least' | 'not_measured'

export interface ReceiptCount {
  status: ReceiptStatus
  count: number
}

export interface PlatformReceipt {
  from: string
  to: string
  idle_sleep: {
    status: ReceiptStatus
    sleeps: number
    asleep_seconds: number
    measured_seconds: number
    memory_gib_hours: number | null
  }
  unhealthy_restarts: ReceiptCount
  stopped_restarts: ReceiptCount
  auto_rollbacks: ReceiptCount
  restore_proven_backups: ReceiptCount
  wakes: {
    status: ReceiptStatus
    wakes: number
    failed: number
    timed: number
    p50_ms: number | null
    p95_ms: number | null
  }
  requests_served_on_wake: ReceiptCount
}

export function platformReceiptQueryOptions() {
  return queryOptions({
    queryKey: ['platform-receipt'] as const,
    queryFn: ({ signal }) =>
      apiRequest<PlatformReceipt>('/api/v1/platform-receipt', {
        fallbackMessage: 'fetch platform receipt failed',
        signal,
      }),
    staleTime: 5 * 60_000,
  })
}

// ref: 44c3fbed5212
