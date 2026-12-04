// Hub queue: GET /api/v1/hub/queue, and the cancel route each row names.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { hubKeys } from './hub'
import { useApiMutation } from './useApiMutation'

export const HUB_QUEUE_TYPES = [
  'build',
  'deploy',
  'pipeline_run',
  'pipeline_job',
] as const

export const HUB_QUEUE_STATES = ['running', 'waiting'] as const

export const HUB_BLOCKERS = [
  'slot',
  'project_slot',
  'memory_pressure',
  'queue_paused',
  'freeze',
  'approval',
  'runner',
  'app_busy',
  'concurrency',
  'dependency',
  'held',
  'starting',
] as const

export interface HubBlocker {
  code: string
  until?: string
  deploy_id?: string
}

export interface HubQueueItem {
  id: string
  kind: (typeof HUB_QUEUE_TYPES)[number]
  state: (typeof HUB_QUEUE_STATES)[number]
  app: string
  title?: string
  blocker?: HubBlocker
  since: string
  age_seconds: number
  runner?: string
  deploy_id?: string
  run_id?: string
  job_key?: string
  can_cancel: boolean
  cancel_path?: string
}

export interface HubRunner {
  id: string
  name: string
  kind: string
  status: string
  pressure: string
  slots_used: number
  slots_total: number
  builds_waiting: number
  pipeline_jobs: number
}

export interface HubQueue {
  queue_state: string
  slots: { used: number; total: number }
  running: number
  waiting: number
  blockers: Record<string, number>
  items: HubQueueItem[]
  runners: HubRunner[]
  truncated: boolean
}

export interface HubQueueFilters {
  app?: string
  type?: string
  state?: string
  blocker?: string
  project?: string
}

export function hubQueueUrl(f: HubQueueFilters): string {
  const q = new URLSearchParams()
  if (f.app) q.set('app', f.app)
  if (f.type) q.set('kind', f.type)
  if (f.state) q.set('state', f.state)
  if (f.blocker) q.set('blocker', f.blocker)
  if (f.project) q.set('project', f.project)
  const qs = q.toString()
  return qs ? `/api/v1/hub/queue?${qs}` : '/api/v1/hub/queue'
}

async function fetchHubQueue(f: HubQueueFilters): Promise<HubQueue> {
  const res = await fetch(hubQueueUrl(f))
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `hub queue failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as HubQueue
}

export function useHubQueue(f: HubQueueFilters) {
  return useQuery({
    queryKey: [...hubKeys.all, 'queue', f] as const,
    queryFn: () => fetchHubQueue(f),
    refetchInterval: pollMs('active'),
  })
}

export function useCancelHubWork() {
  return useApiMutation<void, string>({
    fn: async (path) => {
      const res = await fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `cancel failed: ${String(res.status)}`),
        )
      }
    },
    invalidate: [hubKeys.all],
  })
}

// ref: 281f1c9cccdd
