import type { TFunction } from 'i18next'
import { ApiError } from '../../../lib/apiError'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'

const STEP_UP_CODES = new Set([
  'step_up_unavailable',
  'step_up_session_only',
  'step_up_invalid',
  'step_up_locked',
  'missing_grant',
  'forbidden',
])

export const isNoAccess = (e: unknown) =>
  e instanceof ApiError && (e.code === 'missing_grant' || e.status === 403)

// Known refusals get their own words; anything else stays a plain sentence, never a raw server string.
export function protectMessage(e: unknown, t: TFunction<'cloudflareHub'>) {
  if (e instanceof ApiError && STEP_UP_CODES.has(e.code ?? '')) {
    return hubStepUpMessage(e, t)
  }
  if (isNoAccess(e)) return t('protect.noAccess')
  return t('protect.errorGeneric')
}

// ref: c19fd140767a
