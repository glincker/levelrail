// POST /api/v1/sleep/bulk/plan (dry run) and /api/v1/sleep/bulk (internal/api/sleep_bulk.go).

import { apiRequest } from '../lib/apiRequest'

export type SleepAction = 'sleep' | 'wake'

export type SleepItemStatus =
  'ready' | 'skipped' | 'blocked' | 'denied' | 'not_found' | 'done' | 'failed'

export interface SleepBulkItem {
  kind: 'app' | 'database'
  name: string
  wave: number
  status: SleepItemStatus
  reasons: { code: string; detail: string }[]
  dependents?: string[]
  hidden_dependents?: number
}

export interface SleepBulkPlan {
  action: SleepAction
  applied: boolean
  plan_hash: string
  items: SleepBulkItem[]
}

export interface SleepBulkRequest {
  action: SleepAction
  apps?: string[]
  databases?: string[]
  expected_plan_hash?: string
}

export function planSleepBulk(req: SleepBulkRequest): Promise<SleepBulkPlan> {
  return apiRequest<SleepBulkPlan>('/api/v1/sleep/bulk/plan', {
    method: 'POST',
    body: req,
    fallbackMessage: 'sleep plan failed',
  })
}

export function applySleepBulk(req: SleepBulkRequest): Promise<SleepBulkPlan> {
  return apiRequest<SleepBulkPlan>('/api/v1/sleep/bulk', {
    method: 'POST',
    body: req,
    fallbackMessage: 'bulk sleep failed',
  })
}

// ref: 7db2549cf70c
