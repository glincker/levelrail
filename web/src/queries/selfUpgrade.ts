// Self-upgrade plan, start and attempts, and server readiness for
// Settings > Updates (internal/api/self_upgrade.go, server_readiness.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { ApiError, isDemoFinalError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { updatesKeys, type EdgeGuidance } from './updates'

export interface SelfUpgradeBreaking {
  id: string
  version: string
  summary: string
  requires_ack: boolean
}

export interface SelfUpgradeDisk {
  known: boolean
  free_bytes: number
  required_bytes: number
  db_bytes: number
  ok: boolean
}

export interface SelfUpgradeBackup {
  will_take: boolean
  dir?: string
  restore_command?: string
}

export interface PendingMigration {
  version: number
  name: string
}

export interface MigrationDryRunResult {
  ok: boolean
  applied: PendingMigration[]
  duration_ms: number
  error?: string
  from_schema: number
  to_schema: number
}

export interface SelfUpgradeSkipped {
  version: string
  notes: string
  breaking: SelfUpgradeBreaking[]
}

export interface SelfUpgradePlan {
  skipped?: SelfUpgradeSkipped[]
  current_version: string
  target_version: string
  breaking: SelfUpgradeBreaking[]
  notes_available: boolean
  can_apply: boolean
  cannot_apply_reason?: string
  command: string
  steps: string[]
  db_schema_version?: number
  target_schema_version?: number
  pending_migrations?: number
  pending_migration_list?: PendingMigration[]
  disk?: SelfUpgradeDisk
  downtime_seconds?: number
  restart_behaviour?: string
  backup?: SelfUpgradeBackup
  signature_pinned?: boolean
  signature_pinned_version?: string
  edge?: EdgeGuidance
  // Absent on container installs, which have no host commands to run.
  rollback_commands?: string[]
}

export type AttemptOutcome =
  'running' | 'succeeded' | 'rolled_back' | 'refused' | 'failed'

export interface SelfUpgradeStep {
  name: string
  status: 'ok' | 'failed' | 'skipped'
  detail: string
  at: string
  duration_ms: number
  warnings?: SelfUpgradeWarning[]
}

// A check that did not pass and did not stop the upgrade.
export interface SelfUpgradeWarning {
  check: string
  verdict: 'inconclusive' | 'bad'
  detail: string
}

export interface SelfUpgradeLogLine {
  at: string
  step: string
  line: string
}

export interface SelfUpgradeAttempt {
  id: string
  from_version: string
  to_version: string
  from_schema: number
  to_schema: number
  initiator: string
  outcome: AttemptOutcome
  failed_step: string
  error: string
  backup_name: string
  acked: string[]
  steps: SelfUpgradeStep[]
  current_step: string
  log: SelfUpgradeLogLine[]
  started_at: string
  finished_at: string
  database_restored?: boolean
  rolled_back_minutes?: number
  failure?: SelfUpgradeFailure
}

export interface SelfUpgradeFailure {
  cause: string
  primary: 'cleanup' | 'retry' | 'rollback' | 'none'
  fix_id?: string
  retryable: boolean
  rollbackable: boolean
  cli?: string
}

export type AttemptAction = 'fix' | 'retry' | 'rollback'

// The server starts an upgrade asynchronously, so a successful POST is
// remembered until the new attempt shows up.
export interface StartingUpgrade {
  since: number
  /** Attempt ids seen before the start, null when none were loaded. */
  known: string[] | null
}

export const STARTING_UPGRADE_KEY = ['upgrade-starting'] as const

export function markUpgradeStarting(client: QueryClient) {
  const list = client.getQueryData<SelfUpgradeAttempt[]>([
    ...updatesKeys.all,
    'self-upgrade',
    'attempts',
  ])
  client.setQueryData<StartingUpgrade | null>(STARTING_UPGRADE_KEY, {
    since: Date.now(),
    known: list?.map((a) => a.id) ?? null,
  })
}

export function useStartingUpgrade(): StartingUpgrade | null {
  const { data } = useQuery({
    queryKey: STARTING_UPGRADE_KEY,
    queryFn: (): StartingUpgrade | null => null,
    enabled: false,
  })
  return data ?? null
}

export function useAttemptAction() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (input: {
      id: string
      action: AttemptAction
      skipRestoreCheck?: boolean
      /** The user confirmed that the cleanup deletes data. */
      confirm?: boolean
    }): Promise<{ outcome?: string; detail?: string }> => {
      const res = await fetch(
        `/api/v1/updates/self-upgrade/attempts/${encodeURIComponent(input.id)}/${input.action}`,
        input.skipRestoreCheck || input.confirm
          ? {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                skip_restore_check: input.skipRestoreCheck,
                confirm: input.confirm,
              }),
            }
          : { method: 'POST' },
      )
      if (!res.ok) throw await failure(res, `${input.action} upgrade attempt`)
      return (await res.json()) as { outcome?: string; detail?: string }
    },
    onSuccess: (data, input) => {
      if (input.action === 'retry' && !data.outcome)
        markUpgradeStarting(queryClient)
      return queryClient.invalidateQueries({ queryKey: selfUpgradeKeys.all })
    },
    onError: () =>
      queryClient.invalidateQueries({ queryKey: selfUpgradeKeys.all }),
  })
}

export interface ReadinessCheck {
  id: string
  name: string
  status: 'pass' | 'warn' | 'fail' | 'info'
  detail: string
  fix?: string
}

export interface ServerReadiness {
  checks: ReadinessCheck[]
  mode: 'own_ports' | 'behind_proxy'
  proxy?: string
  holders?: Record<string, string>
  next_step: string
  blocked: boolean
  summary: string
}

export const UPGRADE_POLL_MS = 3_000

// Worker heartbeat for the running attempt, or a summary of the last
// finished one. Every field is optional so an older server still works.
export interface UpgradeProgress {
  attempt_id?: string
  step?: string
  bytes_downloaded?: number
  total_bytes?: number | null
  last_progress_at?: string
  started_at?: string
  stalled?: boolean
  stall_seconds?: number
  can_cancel?: boolean
  can_retry?: boolean
  cancel_requested?: boolean
  message?: string
}

export interface SelfUpgradeStatus {
  current_version: string
  running: SelfUpgradeAttempt | null
  last_finished: SelfUpgradeAttempt | null
  verified: boolean
  progress?: UpgradeProgress | null
  install?: SelfUpgradeInstall
  last_backup_at?: string
}

export interface SelfUpgradeInstall {
  kind: 'container' | 'service' | 'binary'
  manager?: 'compose' | 'unraid'
  host?: 'synology'
  pinned_image?: string
  blocker?: string
  reason?: string
  fix_command?: string
  manual_command?: string
}

export class UpgradeRunningError extends ApiError {
  readonly attemptId: string

  constructor(message: string, attemptId: string) {
    super(409, message)
    this.attemptId = attemptId
  }
}

export const selfUpgradeKeys = {
  all: [...updatesKeys.all, 'self-upgrade'] as const,
  plan: (target: string) =>
    [...updatesKeys.all, 'self-upgrade', 'plan', target] as const,
  attempts: () => [...updatesKeys.all, 'self-upgrade', 'attempts'] as const,
  status: () => [...updatesKeys.all, 'self-upgrade', 'status'] as const,
  readiness: (domain: string) => ['system', 'readiness', domain] as const,
}

async function failure(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function selfUpgradePlanQueryOptions(target: string) {
  return queryOptions({
    queryKey: selfUpgradeKeys.plan(target),
    queryFn: async ({ signal }): Promise<SelfUpgradePlan> => {
      const qs = target ? `?target=${encodeURIComponent(target)}` : ''
      return apiRequest<SelfUpgradePlan>(
        `/api/v1/updates/self-upgrade/plan${qs}`,
        { fallbackMessage: 'fetch upgrade plan failed', signal },
      )
    },
    staleTime: 60_000,
    retry: false,
  })
}

export function selfUpgradeAttemptsQueryOptions(refetchMs: number | false) {
  return queryOptions({
    queryKey: selfUpgradeKeys.attempts(),
    queryFn: async ({ signal }): Promise<SelfUpgradeAttempt[]> => {
      const body = await apiRequest<{ attempts: SelfUpgradeAttempt[] }>(
        '/api/v1/updates/self-upgrade/attempts',
        { fallbackMessage: 'fetch upgrade attempts failed', signal },
      )
      return body.attempts
    },
    staleTime: 5_000,
    refetchInterval: refetchMs,
    // Capped so a restarted control plane is picked up within one poll.
    retryDelay: UPGRADE_POLL_MS,
    retry: (_n: number, e: Error) => !isDemoFinalError(e),
  })
}

export function selfUpgradeStatusQueryOptions(enabledPoll = true) {
  return queryOptions({
    queryKey: selfUpgradeKeys.status(),
    queryFn: async ({ signal }): Promise<SelfUpgradeStatus> => {
      return apiRequest<SelfUpgradeStatus>(
        '/api/v1/updates/self-upgrade/status',
        { fallbackMessage: 'fetch upgrade status failed', signal },
      )
    },
    staleTime: 5_000,
    refetchInterval: (q) =>
      enabledPoll && q.state.data?.running ? UPGRADE_POLL_MS : false,
    retryDelay: UPGRADE_POLL_MS,
    retry: (_n: number, e: Error) => !isDemoFinalError(e),
  })
}

export function serverReadinessQueryOptions(domain: string) {
  return queryOptions({
    queryKey: selfUpgradeKeys.readiness(domain),
    queryFn: async ({ signal }): Promise<ServerReadiness> => {
      const qs = domain ? `?domain=${encodeURIComponent(domain)}` : ''
      return apiRequest<ServerReadiness>(`/api/v1/system/readiness${qs}`, {
        fallbackMessage: 'fetch server readiness failed',
        signal,
      })
    },
    staleTime: 30_000,
    retry: false,
  })
}

export function useStartSelfUpgrade() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (input: {
      target: string
      ack: string[]
      skip_backup?: boolean
    }): Promise<{ status: string; target_version: string }> => {
      const res = await fetch('/api/v1/updates/self-upgrade', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(input),
      })
      if (res.status === 409) {
        const body = (await res
          .clone()
          .json()
          .catch(() => ({}))) as { running_attempt_id?: string }
        if (body.running_attempt_id) {
          throw new UpgradeRunningError(
            'an upgrade is already running',
            body.running_attempt_id,
          )
        }
      }
      if (!res.ok) throw await failure(res, 'start upgrade')
      return (await res.json()) as { status: string; target_version: string }
    },
    onSuccess: () => {
      markUpgradeStarting(queryClient)
      return queryClient.invalidateQueries({ queryKey: selfUpgradeKeys.all })
    },
    // All of updates: a refusal can be new running work the preflight has not seen.
    onError: () => queryClient.invalidateQueries({ queryKey: updatesKeys.all }),
  })
}

// Applies pending migrations to a copy of the database; the real one is
// never written. 403, 404 and 501 mean the server cannot do it.
export function useMigrationDryRun() {
  return useMutation({
    mutationFn: async (): Promise<MigrationDryRunResult> => {
      return apiRequest<MigrationDryRunResult>(
        '/api/v1/updates/migration-dry-run',
        { method: 'POST', fallbackMessage: 'migration dry run failed' },
      )
    },
  })
}
