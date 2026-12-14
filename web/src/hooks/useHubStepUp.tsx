import { useCallback, useRef, useState, type ReactNode } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { StepUpDialog } from '../components/env/StepUpDialog'
import { ApiError } from '../lib/apiError'
import { CfApiError } from '../queries/cloudflareApi'
import { isStepUpRequired } from '../queries/envProtection'
import { useStepUpGate } from './useStepUpGate'

type Translate = TFunction<'cloudflareHub'>

// Maps the step-up refusal codes to a translated message; other errors keep theirs.
export function hubStepUpMessage(error: unknown, t: Translate): string {
  if (error instanceof ApiError) {
    switch (error.code) {
      case 'step_up_unavailable':
        return t('stepUp.unavailable')
      case 'step_up_session_only':
        return t('stepUp.sessionOnly')
      case 'step_up_invalid':
        return t('stepUp.invalid')
      case 'step_up_locked':
        return t('stepUp.locked')
      case 'missing_grant':
        return error instanceof CfApiError &&
          error.action === 'cloudflare.dns.write'
          ? t('stepUp.missingDnsGrant')
          : t('stepUp.missingGrant')
      case 'forbidden':
        return t('stepUp.forbidden')
    }
    return error.message
  }
  return error instanceof Error ? error.message : String(error)
}

// Shared by every hub: runs a critical request, and on step_up_required asks
// for the grant (password plus TOTP or passkey) and retries the same request.
export function useHubStepUp(
  provider: string,
  onError: (error: unknown) => void,
) {
  const { t } = useTranslation('cloudflareHub')
  const [reason, setReason] = useState('')
  const gate = useStepUpGate(onError)
  const { guard, hold } = gate
  const run = useCallback(
    (action: () => Promise<void>, why = '') => {
      setReason(why)
      return guard({ action: 'hub_critical', app: provider }, action)
    },
    [guard, provider],
  )
  const waiting = useRef<(() => void) | null>(null)
  const finish = useCallback(() => {
    waiting.current?.()
    waiting.current = null
  }, [])
  // Like run, but the promise settles only once the action ran or the dialog
  // was cancelled, so callers can keep their busy flag up. upfront asks for
  // the confirmation before the real request when the plan already needs it.
  const settle = useCallback(
    (action: () => Promise<void>, why = '', upfront = false) => {
      setReason(why)
      return new Promise<void>((resolve) => {
        waiting.current = resolve
        const wrapped = async () => {
          try {
            await action()
            finish()
          } catch (e) {
            if (!isStepUpRequired(e)) finish()
            throw e
          }
        }
        const scope = { action: 'hub_critical', app: provider } as const
        if (upfront) hold(scope, wrapped)
        else void guard(scope, wrapped)
      })
    },
    [guard, hold, provider, finish],
  )
  const dialog: ReactNode = (
    <StepUpDialog
      scope={gate.pending?.scope ?? null}
      description={
        reason
          ? t('stepUp.descriptionReason', { reason })
          : t('stepUp.description')
      }
      onVerified={() => {
        void gate.onVerified()
      }}
      onCancel={() => {
        gate.cancel()
        finish()
      }}
    />
  )
  return { run, settle, dialog }
}

// ref: a9bccdbd04d5
