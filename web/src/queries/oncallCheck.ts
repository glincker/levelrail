// Matches internal/oncall/check.go and internal/api/oncall_check.go.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { onCallKeys, type OnCallOverride, type OnCallSchedule } from './oncall'
import { useApiMutation } from './useApiMutation'

export type OnCallVerdict = 'reaches' | 'late' | 'nobody'

export interface OnCallIssue {
  code: string
  step?: number
  user_id?: string
  channel_id?: string
  channel?: string
  warning?: boolean
}

export interface OnCallSpan {
  from: string
  until: string
  user_id?: string
  override?: boolean
  verdict: OnCallVerdict
  issues: OnCallIssue[]
}

export interface OnCallReport {
  schedule_id: string
  schedule: string
  verdict: OnCallVerdict
  from: string
  until: string
  spans: OnCallSpan[]
}

const BASE = '/api/v1/oncall/schedules'
const checkKey = [...onCallKeys.all, 'check'] as const

export function useOnCallCheck(schedule: OnCallSchedule) {
  return useQuery({
    // An edit or a new override changes the answer.
    queryKey: [
      ...checkKey,
      schedule.id,
      schedule.updated_at,
      schedule.overrides.map((o) => o.id).join(','),
    ],
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<OnCallReport>(
        `${BASE}/${encodeURIComponent(schedule.id)}/check`,
        { signal, fallbackMessage: 'check on-call schedule failed' },
      ),
  })
}

export interface OnCallCoverInput {
  user_id: string
  channel_id?: string
  starts_at: string
  ends_at: string
}

export function useCoverOnCall(scheduleId: string) {
  return useApiMutation<OnCallOverride, OnCallCoverInput>({
    meta: { errorToast: false },
    invalidate: [onCallKeys.schedules(), onCallKeys.now(), checkKey],
    fn: (body) =>
      apiRequest<OnCallOverride>(
        `${BASE}/${encodeURIComponent(scheduleId)}/overrides`,
        { method: 'POST', body, fallbackMessage: 'add override failed' },
      ),
  })
}

// ref: cff26c57a8d4
