// Crowded start times and spreading them (internal/api/schedule_spread.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface SpreadSpot {
  server?: string
  time: string
  count: number
  ids: string[]
}

export interface SchedulePressure {
  timezone: string
  window: string
  threshold: number
  basis: string
  total: number
  hidden: number
  hours: number[]
  spots: SpreadSpot[]
}

export interface SpreadRow {
  id: string
  kind: string
  target: string
  label?: string
  server?: string
  timezone: string
  old_cron: string
  new_cron?: string
  old_next?: string
  new_next?: string
  reason?: string
  warnings: string[] | null
  selected: boolean
}

export interface SpreadPlan {
  pressure: SchedulePressure
  rows: SpreadRow[] | null
  plan_hash: string
}

export interface SpreadApplyRequest {
  rows: SpreadRow[]
  plan_hash: string
  only?: string[]
}

export interface SpreadApplyResult {
  items: { id: string; status: string; message?: string }[] | null
  undo?: SpreadApplyRequest
}

const pressureKey = ['schedule-pressure'] as const

export function useSchedulePressure() {
  return useQuery({
    queryKey: pressureKey,
    queryFn: ({ signal }) =>
      apiRequest<SchedulePressure>('/api/v1/schedules/pressure', {
        fallbackMessage: 'fetch schedule pressure failed',
        signal,
      }),
  })
}

export function useSpreadPlan() {
  return useQuery({
    queryKey: ['schedule-spread-plan'] as const,
    queryFn: ({ signal }) =>
      apiRequest<SpreadPlan>('/api/v1/schedules/spread/plan', {
        method: 'POST',
        body: {},
        fallbackMessage: 'plan schedule spread failed',
        signal,
      }),
    // A plan is bound to the times it was made from, so never reuse an old one.
    gcTime: 0,
  })
}

// One request per row, so each undo is kept before the next change is made.
export function useApplySpread() {
  return useApiMutation({
    fn: async ({ requests, onStep }: SpreadSteps) => {
      for (const body of requests) {
        onStep(
          await apiRequest<SpreadApplyResult>(
            '/api/v1/schedules/spread/apply',
            {
              method: 'POST',
              body,
              fallbackMessage: 'apply schedule spread failed',
            },
          ),
        )
      }
    },
    invalidate: [pressureKey, ['schedule-overview']],
    invalidateOnError: [pressureKey, ['schedule-overview']],
  })
}

export interface SpreadSteps {
  requests: SpreadApplyRequest[]
  onStep: (result: SpreadApplyResult) => void
}

// ref: fbc99b698c56
