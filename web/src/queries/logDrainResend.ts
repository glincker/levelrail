import { useQuery } from '@tanstack/react-query'
import { requestJson } from './pipelines'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface LogResendPlan {
  app_name: string
  host: string
  holes: { from: string; to: string; lines: number }[]
  lines: number
  first?: string
  last?: string
  expired?: boolean
  max_lines: number
  plan_id: string
}

export interface LogResendStatus {
  state: 'idle' | 'running' | 'done' | 'failed' | 'stopped'
  sent: number
  total: number
  error?: string
}

const POLL_MS = 2000

const key = (app: string) => ['log-drain-resend', app] as const
const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/log-drain`

export function useMissedLogs(app: string) {
  return useQuery({
    queryKey: [...key(app), 'missed'],
    queryFn: ({ signal }) =>
      requestJson<LogResendPlan>(`${base(app)}/missed`, 'load missed logs', {
        signal: readSignal(signal),
      }),
    refetchInterval: 30_000,
    retry: false,
  })
}

export function useLogResend(app: string) {
  return useQuery({
    queryKey: [...key(app), 'status'],
    queryFn: ({ signal }) =>
      requestJson<LogResendStatus>(`${base(app)}/resend`, 'load resend', {
        signal: readSignal(signal),
      }),
    refetchInterval: (q) =>
      q.state.data?.state === 'running' ? POLL_MS : false,
    retry: false,
  })
}

export function useStartLogResend(app: string) {
  return useApiMutation({
    fn: (planId: string) =>
      requestJson<LogResendStatus>(`${base(app)}/resend`, 'send missed logs', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ plan_id: planId }),
      }),
    invalidate: [key(app)],
    invalidateOnError: [key(app)],
  })
}

export function useStopLogResend(app: string) {
  return useApiMutation({
    fn: () =>
      requestJson<LogResendStatus>(`${base(app)}/resend`, 'stop resend', {
        method: 'DELETE',
      }),
    invalidate: [key(app)],
    invalidateOnError: [key(app)],
  })
}

// ref: 70e1ea26a679
