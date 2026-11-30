import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useErrorText } from '../../lib/errorText'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import {
  EMERGENCY_LOCK_CONFIRM,
  EMERGENCY_LOCK_STEP_UP,
  EMERGENCY_REASON_MAX,
  EMERGENCY_UNLOCK_CONFIRM,
  useLockInstance,
  useUnlockInstance,
  type EmergencyLockOutcome,
  type EmergencyLockState,
} from '../../queries/emergencyLock'
import { StepUpDialog } from '../env/StepUpDialog'

export type EmergencyMode = 'lock' | 'unlock'

interface Props {
  mode: EmergencyMode
  open: boolean
  onOpenChange: (open: boolean) => void
  onLocked?: (outcome: EmergencyLockOutcome) => void
  onUnlocked?: (state: EmergencyLockState) => void
}

// Typed confirmation, a reason and a fresh step-up: the server refuses without all three.
export function EmergencyLockDialog({
  mode,
  open,
  onOpenChange,
  onLocked,
  onUnlocked,
}: Props) {
  const { t } = useTranslation('emergencyLock')
  const reasonId = useId()
  const errorText = useErrorText()
  const lock = useLockInstance()
  const unlock = useUnlockInstance()
  const [reason, setReason] = useState('')
  const [error, setError] = useState<string | null>(null)
  const gate = useStepUpGate((err) => {
    setError(errorText(err).message)
  })
  const isLock = mode === 'lock'
  const confirm = isLock ? EMERGENCY_LOCK_CONFIRM : EMERGENCY_UNLOCK_CONFIRM
  const pending = lock.isPending || unlock.isPending
  const effects = isLock
    ? [
        t('dialog.lock.effects.deploys'),
        t('dialog.lock.effects.keeps'),
        t('dialog.lock.effects.sessions'),
        t('dialog.lock.effects.tokens'),
        t('dialog.lock.effects.actor'),
      ]
    : [
        t('dialog.unlock.effects.deploys'),
        t('dialog.unlock.effects.revoked'),
        t('dialog.unlock.effects.pushes'),
      ]

  const close = (next: boolean) => {
    if (!next) {
      setReason('')
      setError(null)
    }
    onOpenChange(next)
  }

  const submit = () => {
    setError(null)
    const req = { confirm, reason: reason.trim() }
    void gate.guard(EMERGENCY_LOCK_STEP_UP, async () => {
      if (isLock) {
        onLocked?.(await lock.mutateAsync(req))
      } else {
        onUnlocked?.(await unlock.mutateAsync(req))
      }
      close(false)
    })
  }

  return (
    <>
      <ConfirmDialog
        // Hidden while the password check is up, so the typed reason survives it.
        open={open && gate.pending === null}
        onOpenChange={close}
        title={t(`dialog.${mode}.title`)}
        description={t(`dialog.${mode}.description`)}
        consequences={effects}
        confirmLabel={t(`dialog.${mode}.confirm`)}
        pendingLabel={t(`dialog.${mode}.pending`)}
        tone={isLock ? 'destructive' : 'default'}
        solidConfirm={isLock}
        focusCancel
        requireTyped={confirm}
        pending={pending}
        confirmDisabled={reason.trim() === ''}
        error={error}
        onConfirm={submit}
      >
        <div className="space-y-1.5">
          <Label htmlFor={reasonId}>{t('dialog.reasonLabel')}</Label>
          <Input
            id={reasonId}
            value={reason}
            maxLength={EMERGENCY_REASON_MAX}
            placeholder={t('dialog.reasonPlaceholder')}
            autoComplete="off"
            onChange={(e) => {
              setReason(e.target.value)
            }}
          />
          <p className="text-xs text-muted-foreground">
            {t('dialog.reasonHint', { max: EMERGENCY_REASON_MAX })}
          </p>
        </div>
      </ConfirmDialog>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t(`dialog.${mode}.stepUp`)}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </>
  )
}
