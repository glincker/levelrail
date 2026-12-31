import { useEffect, useRef } from 'react'
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

// Poll cadence while a run is in flight; settled state stops polling.
const POLL_2000_MS = 2000

export interface ControlPlaneDrWarning {
  code: string
  message: string
}

export interface ControlPlaneDrDrill {
  at?: string
  ok: boolean
  partial: boolean
  detail: string
  duration_ms: number
}

export interface ControlPlaneDrChecklist {
  destination_chosen: boolean
  recipient_set: boolean
  escrow_acknowledged: boolean
  drill_passed: boolean
}

export interface ControlPlaneDr {
  enabled: boolean
  configured: boolean
  target_id: string
  target_name?: string
  install_id: string
  recipients: string[]
  schedule: string
  drill_schedule: string
  retain_daily: number
  retain_weekly: number
  retain_monthly: number
  escrow_target_id: string
  escrow_generated_at?: string
  escrow_acked_at?: string
  next_backup_at?: string
  next_drill_at?: string
  last_backup_at?: string
  last_backup_key?: string
  last_backup_error?: string
  last_attempt_at?: string
  last_drill: ControlPlaneDrDrill
  drill_identity_configured: boolean
  backup_running: boolean
  drill_running: boolean
  checklist: ControlPlaneDrChecklist
  warnings: ControlPlaneDrWarning[]
  replica?: ControlPlaneDrReplica
  readiness?: 'off' | 'stale' | 'unproven' | 'ready'
  copy?: ControlPlaneDrCopy
  include_certs?: boolean
}

export interface ControlPlaneDrCopy {
  target_id: string
  target_name?: string
  last_at?: string
  last_error?: string
  lag_seconds: number
  behind: boolean
}

export type RehearsalReason =
  | 'not_configured'
  | 'no_backup'
  | 'backup_damaged'
  | 'newer_schema'
  | 'drill_key_missing'
  | 'drill_key_wrong'
  | 'resources_blocked'
  | 'busy'
  | 'timed_out'
  | 'unsupported'
  | 'could_not_run'

export interface RehearsalStep {
  name: string
  status: 'pass' | 'fail' | 'skipped'
  detail?: string
  reason?: string
  duration_ms: number
}

export interface RecoveryRehearsal {
  id: string
  state: 'passed' | 'failed' | 'running' | 'interrupted'
  started_at: string
  finished_at: string
  steps: RehearsalStep[]
  current_step?: string
  measured_rto_seconds: number
  measured_rpo_seconds?: number
  target_rto_seconds?: number
  target_rpo_seconds?: number
  rpo_met?: boolean
  rto_met?: boolean
}

export interface RehearsalStatus {
  running: boolean
  report?: RecoveryRehearsal
  current?: RecoveryRehearsal
  history?: RecoveryRehearsal[]
}

export interface ControlPlaneDrReplica {
  enabled: boolean
  interval_seconds: number
  last_ship_at?: string
  last_ship_ms?: number
  last_size_bytes?: number
  last_error?: string
  pending_since?: string
}

export interface ControlPlaneDrSettings {
  enabled: boolean
  target_id: string
  recipients: string[]
  schedule: string
  drill_schedule: string
  retain_daily: number
  retain_weekly: number
  retain_monthly: number
  escrow_target_id: string
  copy_target_id?: string
  include_certs?: boolean
}

export interface ControlPlaneDrRemoteBackup {
  key: string
  created_at: string
  size_bytes: number
  complete: boolean
}

export interface ControlPlaneEscrowBundle {
  armored: string
  instructions: string
  fingerprint: string
  recipient_count: number
  created_at: string
  uploaded_key?: string
}

export interface ControlPlaneRestoreStep {
  id: string
  state: 'done' | 'todo' | 'blocked'
}

export interface ControlPlaneRestorePlan {
  ready: boolean
  backup?: { key: string; created_at: string; size_bytes: number }
  install_id?: string
  source?: string
  endpoint?: string
  command?: string
  steps: ControlPlaneRestoreStep[]
  warnings: string[]
  binary_name: string
}

export interface ControlPlaneDrKeypair {
  recipient: string
  identity: string
}

export const controlPlaneDrKeys = {
  all: ['control-plane-dr'] as const,
  status: () => [...controlPlaneDrKeys.all, 'status'] as const,
  restorePlan: () => [...controlPlaneDrKeys.all, 'restore-plan'] as const,
  rehearsal: () => [...controlPlaneDrKeys.all, 'gameday'] as const,
  backups: () => [...controlPlaneDrKeys.all, 'backups'] as const,
}

const BASE = '/api/v1/system/control-plane-dr'

async function request<T>(
  path: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(BASE + path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

function jsonInit(method: string, body?: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  }
}

export function controlPlaneDrQueryOptions() {
  return queryOptions({
    queryKey: controlPlaneDrKeys.status(),
    queryFn: ({ signal }) =>
      request<ControlPlaneDr>(
        '',
        { signal: readSignal(signal) },
        'load status',
      ),
    retry: false,
  })
}

export function useControlPlaneDr() {
  return useQuery({
    ...controlPlaneDrQueryOptions(),
    refetchInterval: (query) =>
      query.state.data?.backup_running || query.state.data?.drill_running
        ? POLL_2000_MS
        : false,
  })
}

function useInvalidating<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient()
  return useMutation<TData, Error, TVars>({
    mutationFn: fn,
    onSuccess: () => qc.invalidateQueries({ queryKey: controlPlaneDrKeys.all }),
  })
}

export function useUpdateControlPlaneDr() {
  return useInvalidating((s: ControlPlaneDrSettings) =>
    request<ControlPlaneDr>('/settings', jsonInit('PUT', s), 'save settings'),
  )
}

export function useRunControlPlaneDrBackup() {
  return useInvalidating(() =>
    request<{ started: boolean }>('/run', jsonInit('POST'), 'start backup'),
  )
}

export function useRunControlPlaneDrDrill() {
  return useInvalidating(() =>
    request<{ started: boolean }>('/drill', jsonInit('POST'), 'start drill'),
  )
}

const REHEARSAL_HISTORY = 10

// The server keeps the run, so a reload or a lost connection picks the progress up again.
export function useRecoveryRehearsal() {
  const qc = useQueryClient()
  const query = useQuery({
    queryKey: controlPlaneDrKeys.rehearsal(),
    queryFn: ({ signal }) =>
      request<RehearsalStatus>(
        `/gameday?history=${REHEARSAL_HISTORY}`,
        { signal: readSignal(signal) },
        'load rehearsal',
      ),
    retry: false,
    refetchInterval: (q) => (q.state.data?.running ? POLL_2000_MS : false),
  })
  // The run includes a restore drill, so the status shown beside it is old once the run ends.
  const running = query.data?.running ?? false
  const wasRunning = useRef(false)
  useEffect(() => {
    if (wasRunning.current && !running) {
      void qc.invalidateQueries({ queryKey: controlPlaneDrKeys.status() })
    }
    wasRunning.current = running
  }, [qc, running])
  return query
}

// 409 means a run is already going, which the panel then shows, so it is not an error.
export function useStartRecoveryRehearsal() {
  return useApiMutation<{ started: boolean }>({
    fn: async () => {
      try {
        return await request<{ started: boolean }>(
          '/gameday',
          jsonInit('POST'),
          'start rehearsal',
        )
      } catch (err) {
        if (err instanceof ApiError && err.status === 409) {
          return { started: false }
        }
        throw err
      }
    },
    invalidate: [controlPlaneDrKeys.rehearsal()],
  })
}

export function useBuildControlPlaneEscrow() {
  return useInvalidating((req: { recipients: string[]; upload: boolean }) =>
    request<ControlPlaneEscrowBundle>(
      '/escrow',
      jsonInit('POST', req),
      'build escrow bundle',
    ),
  )
}

export function useAckControlPlaneEscrow() {
  return useInvalidating(() =>
    request<ControlPlaneDr>('/escrow/ack', jsonInit('POST'), 'acknowledge'),
  )
}

export function useControlPlaneRestorePlan(enabled: boolean) {
  return useQuery({
    queryKey: controlPlaneDrKeys.restorePlan(),
    queryFn: ({ signal }) =>
      request<ControlPlaneRestorePlan>(
        '/restore-plan',
        { signal: readSignal(signal) },
        'load restore plan',
      ),
    enabled,
    retry: false,
  })
}

export function useGenerateControlPlaneDrKeypair() {
  return useMutation<ControlPlaneDrKeypair, Error, void>({
    mutationFn: () =>
      request<ControlPlaneDrKeypair>(
        '/keys',
        jsonInit('POST'),
        'generate key pair',
      ),
  })
}

export function useControlPlaneDrBackups(enabled: boolean) {
  return useQuery({
    queryKey: controlPlaneDrKeys.backups(),
    queryFn: async ({ signal }) =>
      (await request<ControlPlaneDrRemoteBackup[] | null>(
        '/backups',
        { signal: readSignal(signal) },
        'list off-site backups',
      )) ?? [],
    enabled,
    retry: false,
  })
}
