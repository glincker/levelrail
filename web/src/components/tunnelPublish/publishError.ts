import type { TFunction } from 'i18next'
import { hubStepUpMessage } from '../../hooks/useHubStepUp'
import { ApiError } from '../../lib/apiError'

const OWN_CODES = new Set([
  'app_not_found',
  'not_connected',
  'invalid_hostname',
  'domain_in_use',
  'confirm_required',
  'not_published',
  'plan_changed',
])

export function publishErrorMessage(
  error: unknown,
  t: TFunction<'tunnelPublish'>,
  tHub: TFunction<'cloudflareHub'>,
): string {
  if (error instanceof ApiError && error.code && OWN_CODES.has(error.code)) {
    return t(`error.${error.code}`)
  }
  return hubStepUpMessage(error, tHub)
}
