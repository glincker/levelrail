import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { postJSON } from './envProtection'

const BASE = '/api/v1/system/host-actions'
// Short, so an unconfirmed SSH change is seen before it rolls back.
const SSH_CONFIRM_POLL_MS = 5_000

export const HOST_ACTIONS_STEP_UP = {
  action: 'manage',
  app: 'host-actions',
} as const

// Power, SSH and Docker changes each use up their own proof.
export function hostActionStepUp(path: HostActionPath) {
  const group = path.split('/')[0]
  return { action: 'manage', app: `host-${group}` } as const
}

export const hostActionKeys = { status: ['host-actions'] as const }

export interface HostActionsStatus {
  available: boolean
  reason?: string
  scheduled_power?: { action: 'reboot' | 'shutdown'; at: string }
  ssh: { applied: boolean; pending_confirm: boolean }
  docker: { config: string; can_revert: boolean }
}

export interface HostActionResult {
  dry_run: boolean
  applied: boolean
  power?: { command: string }
  ssh?: {
    lines: string[]
    key_accounts: string[]
    confirm_seconds: number
    plan_hash: string
  }
  docker?: {
    after: string
    changed: string[]
    restart_needed: boolean
    plan_hash: string
  }
}

export type HostActionPath =
  | 'power'
  | 'power/cancel'
  | 'ssh'
  | 'ssh/confirm'
  | 'ssh/rollback'
  | 'docker'
  | 'docker/revert'

export interface HostActionBody {
  dry_run?: boolean
  confirm?: string
  action?: 'reboot' | 'shutdown'
  delay_minutes?: number
  skip_backup?: boolean
  live_restore?: boolean
  nofile?: number
  plan_hash?: string
}

export function hostActionsQueryOptions() {
  return queryOptions({
    queryKey: hostActionKeys.status,
    queryFn: async ({ signal }) => {
      const res = await fetch(BASE, { signal, cache: 'no-store' })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `${BASE} failed: ${String(res.status)}`),
        )
      }
      return (await res.json()) as HostActionsStatus
    },
    refetchInterval: (q) =>
      q.state.data?.ssh.pending_confirm ? SSH_CONFIRM_POLL_MS : false,
  })
}

export function postHostAction(path: HostActionPath, body: HostActionBody) {
  return postJSON<HostActionResult>(`${BASE}/${path}`, body)
}

// ref: 49fc9c04014b
