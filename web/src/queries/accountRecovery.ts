// Account recovery status (GET /api/v1/auth/recovery-status): which ways back in an admin still has.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { EnvApiError, type StepUpScope } from './envProtection'

export type RecoveryLevel = 'safe' | 'at_risk' | 'exposed'
export type RecoveryPathId =
  | 'email_delivery'
  | 'account_email_verified'
  | 'login_code_enabled'
  | 'mfa_recovery_codes'
  | 'second_admin'
  | 'host_recovery_documented'
export type RecoveryFixId =
  | 'setup_email'
  | 'send_test_email'
  | 'add_account_email'
  | 'enable_login_code'
  | 'regenerate_recovery_codes'
  | 'invite_second_admin'

export interface RecoveryPath {
  id: RecoveryPathId
  scope: 'account' | 'instance'
  state: 'ok' | 'missing' | 'warn'
  fix?: RecoveryFixId
}

export interface RecoveryHostCommand {
  name: string
  usage: string
}

export interface RecoveryStatus {
  level: RecoveryLevel
  paths: RecoveryPath[]
  email: string
  // Root only fields.
  delivery_verified_at?: string
  host_commands?: RecoveryHostCommand[]
  nudge: boolean
}

export interface TestEmailResult {
  to: string
  provider: string
  verified_at: string
}

export const RECOVERY_STEP_UP: StepUpScope = {
  action: 'manage',
  app: 'account-recovery',
}

export const recoveryKeys = {
  status: ['auth', 'recovery-status'] as const,
}

export async function fetchRecoveryStatus(
  signal?: AbortSignal,
): Promise<RecoveryStatus> {
  const res = await fetch('/api/v1/auth/recovery-status', {
    signal,
    cache: 'no-store',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      `fetch recovery status failed: ${res.status}`,
    )
  }
  return (await res.json()) as RecoveryStatus
}

export function recoveryStatusQueryOptions() {
  return queryOptions({
    queryKey: recoveryKeys.status,
    queryFn: ({ signal }) => fetchRecoveryStatus(signal),
    staleTime: 60_000,
    // An older server has no such route: show nothing instead of retrying.
    retry: false,
  })
}

export function useRecoveryStatus() {
  return useQuery(recoveryStatusQueryOptions())
}

export async function sendRecoveryTestEmail(): Promise<TestEmailResult> {
  const res = await fetch('/api/v1/auth/recovery-status/test-email', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({}),
    cache: 'no-store',
  })
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as {
      error?: string
      message?: string
      code?: string
    } | null
    throw new EnvApiError(
      res.status,
      body?.message ?? body?.error ?? `test email failed: ${res.status}`,
      body?.code ?? '',
    )
  }
  return (await res.json()) as TestEmailResult
}

export function useSendRecoveryTestEmail() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: sendRecoveryTestEmail,
    invalidate: [recoveryKeys.status],
  })
}

export function needsAttention(level: RecoveryLevel): boolean {
  return level !== 'safe'
}

// ref: beff65aa417b
