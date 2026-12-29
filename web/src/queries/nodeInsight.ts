import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'

export type TimelineWindow = '24h' | '168h' | '720h'

export interface NodeTimelineSegment {
  state: string
  from: string
  to: string
  seconds: number
}

export interface NodeTimeline {
  from: string
  to: string
  segments: NodeTimelineSegment[]
  transitions: number
  uptime_percent?: number
}

export interface NodeDoctorCheck {
  id: string
  status: 'pass' | 'warn' | 'fail' | 'unknown'
  detail: string
  fix?: string
  fix_command?: string
}

export interface NodeDoctor {
  node_id: string
  reported: boolean
  checks: NodeDoctorCheck[]
  summary: { pass: number; warn: number; fail: number; unknown: number }
}

export interface NodeSkewRow {
  id: string
  name: string
  version?: string
  os?: string
  arch?: string
  online: boolean
  class: 'current' | 'behind' | 'ahead' | 'unknown'
  needs_update: boolean
}

export interface NodeUpgradeStep {
  order: number
  node_id: string
  name: string
  from?: string
  to: string
  note?: string
}

export interface NodeVersionSkew {
  control_plane_version: string
  nodes: NodeSkewRow[]
  current: number
  behind: number
  ahead: number
  unknown: number
  plan: NodeUpgradeStep[]
  auto_update: boolean
  rollout?: AgentRollout
}

export interface AgentRollout {
  wave_size: number
  waves?: number
  state?: 'staged' | 'paused' | 'aborted' | 'resumed'
  current_wave?: number
  on_target?: number
  total?: number
  halted: boolean
  failed_node?: string
  reason?: string
}

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${what} failed`, signal })
}

export const nodeInsightKeys = {
  timeline: (id: string, window: TimelineWindow) =>
    ['nodes', 'detail', id, 'timeline', window] as const,
  doctor: (id: string) => ['nodes', 'detail', id, 'doctor'] as const,
  skew: () => ['nodes', 'version-skew'] as const,
  hardware: (id: string) => ['nodes', 'detail', id, 'hardware'] as const,
}

export function useNodeTimeline(id: string, window: TimelineWindow) {
  return useQuery({
    queryKey: nodeInsightKeys.timeline(id, window),
    queryFn: ({ signal }) =>
      getJson<NodeTimeline>(
        `/api/v1/nodes/${encodeURIComponent(id)}/timeline?window=${window}`,
        'fetch node timeline',
        signal,
      ),
    retry: false,
    refetchInterval: pollMs('steady'),
  })
}

export function useNodeDoctor(id: string, enabled: boolean) {
  return useQuery({
    queryKey: nodeInsightKeys.doctor(id),
    queryFn: ({ signal }) =>
      getJson<NodeDoctor>(
        `/api/v1/nodes/${encodeURIComponent(id)}/doctor`,
        'fetch node doctor',
        signal,
      ),
    enabled,
    retry: false,
  })
}

// Matches internal/api's nodeHardwareResponse.
export interface NodeHardware {
  node_id: string
  reported: boolean
  stale: boolean
  status: 'ok' | 'warn' | 'fail' | 'unknown'
  partial?: boolean
  message?: string
  fix?: string
}

export function useNodeHardware(id: string) {
  return useQuery({
    queryKey: nodeInsightKeys.hardware(id),
    queryFn: ({ signal }) =>
      getJson<NodeHardware>(
        `/api/v1/nodes/${encodeURIComponent(id)}/hardware`,
        'fetch node hardware',
        signal,
      ),
    retry: false,
    refetchInterval: pollMs('steady'),
  })
}

export function useNodeVersionSkew() {
  return useQuery({
    queryKey: nodeInsightKeys.skew(),
    queryFn: ({ signal }) =>
      getJson<NodeVersionSkew>(
        '/api/v1/nodes/version-skew',
        'fetch node version skew',
        signal,
      ),
    retry: false,
    refetchInterval: pollMs('steady'),
  })
}

export type RolloutAction = 'pause' | 'resume' | 'abort'

// A 409 means the rollout moved on, so the card refetches on errors too.
export function useAgentRolloutControl() {
  return useApiMutation({
    fn: async (action: RolloutAction) => {
      const res = await fetch(`/api/v1/agent-update/rollout/${action}`, {
        method: 'POST',
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `${action} rollout failed: ${res.status}`,
          ),
        )
      }
    },
    invalidate: [nodeInsightKeys.skew()],
    invalidateOnError: [nodeInsightKeys.skew()],
  })
}

// Queues a one-time Update anyway for the node; it never turns on automatic updates.
export function useUpdateAgentAnyway() {
  return useApiMutation({
    fn: async (id: string) => {
      const res = await fetch(
        `/api/v1/nodes/${encodeURIComponent(id)}/agent-update/override`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `update anyway failed: ${res.status}`),
        )
      }
    },
    invalidate: [nodeInsightKeys.skew()],
  })
}
