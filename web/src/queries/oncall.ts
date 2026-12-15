// Matches internal/oncall/rotation.go and internal/api/oncall.go.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface OnCallMember {
  user_id: string
  channel_id?: string
}

export interface OnCallOverride {
  id: string
  user_id: string
  channel_id?: string
  starts_at: string
  ends_at: string
  created_by?: string
}

export interface OnCallStep {
  after_minutes: number
  target: 'oncall' | 'next' | 'channel'
  channel_id?: string
}

export type OnCallHandoff = 'daily' | 'weekly'

export interface OnCallSchedule {
  id: string
  name: string
  timezone: string
  handoff: OnCallHandoff
  handoff_weekday: number
  handoff_time: string
  start_date: string
  app?: string
  default_channel_id?: string
  members: OnCallMember[]
  overrides: OnCallOverride[]
  steps: OnCallStep[]
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface OnCallScheduleInput {
  name: string
  timezone: string
  handoff: OnCallHandoff
  handoff_weekday: number
  handoff_time: string
  start_date: string
  app?: string
  default_channel_id?: string
  members: OnCallMember[]
  steps: OnCallStep[]
  enabled: boolean
}

export interface OnCallNow {
  schedule_id: string
  schedule: string
  user_id: string
  channel_id?: string
  override: boolean
  next: OnCallMember
}

export interface OnCallOverrideInput {
  user_id: string
  starts_at: string
  ends_at: string
}

export const onCallKeys = {
  all: ['oncall'] as const,
  schedules: () => [...onCallKeys.all, 'schedules'] as const,
  now: () => [...onCallKeys.all, 'now'] as const,
}

const BASE = '/api/v1/oncall'

export function useOnCallSchedules() {
  return useQuery({
    queryKey: onCallKeys.schedules(),
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<OnCallSchedule[]>(`${BASE}/schedules`, {
        signal,
        fallbackMessage: 'fetch on-call schedules failed',
      }),
  })
}

export function useOnCallNow() {
  return useQuery({
    queryKey: onCallKeys.now(),
    retry: false,
    refetchInterval: 60_000,
    queryFn: ({ signal }) =>
      apiRequest<OnCallNow[]>(`${BASE}/now`, {
        signal,
        fallbackMessage: 'fetch on-call now failed',
      }),
  })
}

const refresh = [onCallKeys.schedules(), onCallKeys.now()]

export function useSaveOnCallSchedule() {
  return useApiMutation<
    OnCallSchedule,
    { id: string | null; body: OnCallScheduleInput }
  >({
    meta: { errorToast: false },
    invalidate: refresh,
    fn: ({ id, body }) =>
      apiRequest<OnCallSchedule>(
        id === null
          ? `${BASE}/schedules`
          : `${BASE}/schedules/${encodeURIComponent(id)}`,
        {
          method: id === null ? 'POST' : 'PUT',
          body,
          fallbackMessage: 'save on-call schedule failed',
        },
      ),
  })
}

export function useDeleteOnCallSchedule() {
  return useApiMutation<null, string>({
    meta: { errorToast: false },
    invalidate: refresh,
    fn: (id) =>
      apiRequest<null>(`${BASE}/schedules/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete on-call schedule failed',
      }),
  })
}

export function useAddOnCallOverride(scheduleId: string) {
  return useApiMutation<OnCallOverride, OnCallOverrideInput>({
    meta: { errorToast: false },
    invalidate: refresh,
    fn: (body) =>
      apiRequest<OnCallOverride>(
        `${BASE}/schedules/${encodeURIComponent(scheduleId)}/overrides`,
        { method: 'POST', body, fallbackMessage: 'add override failed' },
      ),
  })
}

export function useDeleteOnCallOverride(scheduleId: string) {
  return useApiMutation<null, string>({
    meta: { errorToast: false },
    invalidate: refresh,
    fn: (overrideId) =>
      apiRequest<null>(
        `${BASE}/schedules/${encodeURIComponent(scheduleId)}/overrides/${encodeURIComponent(overrideId)}`,
        { method: 'DELETE', fallbackMessage: 'delete override failed' },
      ),
  })
}

// ref: 012bb00e33db
