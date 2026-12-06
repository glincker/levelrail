// Emergency lock (internal/api/emergency_lock.go). Reading and changing it is root only;
// lock and unlock also need a fresh step-up, so a refusal carries step_up_required.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { visibleInterval } from '../lib/idlePause'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { EnvApiError, type StepUpScope } from './envProtection'

export const EMERGENCY_LOCK_STEP_UP: StepUpScope = {
  action: 'manage',
  app: 'emergency-lock',
}

export const EMERGENCY_REASON_MAX = 500
export const EMERGENCY_LOCK_CONFIRM = 'LOCK'
export const EMERGENCY_UNLOCK_CONFIRM = 'UNLOCK'

export interface EmergencyLockState {
  locked: boolean
  reason?: string
  locked_by?: string
  locked_at?: string
  note?: string
}

// Counts the server reports after a lock; any failure also turns the status into 207.
export interface EmergencyLockResult extends EmergencyLockState {
  sessions_revoked: number
  session_revoke_failures: number
  tokens_revoked: number
  token_revoke_failures: number
  internal_tokens_kept: number
}

export interface EmergencyLockOutcome {
  partial: boolean
  result: EmergencyLockResult
}

export interface EmergencyRequest {
  confirm: string
  reason: string
}

export const emergencyLockKeys = {
  state: ['security', 'emergency-lock'] as const,
}

async function readFailure(res: Response, fallback: string): Promise<never> {
  const body = (await res.json().catch(() => null)) as {
    error?: string
    message?: string
    code?: string
  } | null
  throw new EnvApiError(
    res.status,
    body?.message ?? body?.error ?? fallback,
    body?.code ?? '',
  )
}

export async function fetchEmergencyLock(
  signal?: AbortSignal,
): Promise<EmergencyLockState> {
  const res = await fetch('/api/v1/security/emergency-lock', {
    signal,
    cache: 'no-store',
  })
  if (!res.ok) {
    throw new ApiError(res.status, `fetch emergency lock failed: ${res.status}`)
  }
  return (await res.json()) as EmergencyLockState
}

// Only roots may read the lock, so callers pass enabled=false for everyone else.
export function emergencyLockQueryOptions(enabled: boolean) {
  return queryOptions({
    queryKey: emergencyLockKeys.state,
    queryFn: ({ signal }) => fetchEmergencyLock(signal),
    enabled,
    retry: false,
    // Idle pause must not hide a lock someone else just set.
    refetchInterval: visibleInterval(pollMs('active')),
    refetchIntervalInBackground: true,
  })
}

export function useEmergencyLock(enabled: boolean) {
  return useQuery(emergencyLockQueryOptions(enabled))
}

async function post<T>(
  path: string,
  req: EmergencyRequest,
): Promise<{
  status: number
  body: T
}> {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
    cache: 'no-store',
  })
  // 207 is a success with failures, so it is read like a 200.
  if (!res.ok) return readFailure(res, `request failed: ${res.status}`)
  return { status: res.status, body: (await res.json()) as T }
}

export async function lockInstance(
  req: EmergencyRequest,
): Promise<EmergencyLockOutcome> {
  const { status, body } = await post<EmergencyLockResult>(
    '/api/v1/security/emergency-lock',
    req,
  )
  return { partial: status === 207, result: body }
}

export async function unlockInstance(
  req: EmergencyRequest,
): Promise<EmergencyLockState> {
  const { body } = await post<EmergencyLockState>(
    '/api/v1/security/emergency-unlock',
    req,
  )
  return body
}

export function useLockInstance() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: lockInstance,
    invalidate: [emergencyLockKeys.state],
  })
}

export function useUnlockInstance() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: unlockInstance,
    invalidate: [emergencyLockKeys.state],
  })
}
