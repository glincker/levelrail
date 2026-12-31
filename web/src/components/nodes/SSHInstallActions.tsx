import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { StepUpDialog } from '../env/StepUpDialog'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { SSH_HOST_KEY_STEP_UP } from '../../queries/nodeSSHHostKey'
import {
  useAcceptSSHProvisionHostKey,
  useSSHProvisionHostKey,
} from '../../queries/nodeSSHProvision'

// A changed host key is never auto-trusted, and retrying is pointless until it is accepted.
export function SSHInstallActions({
  id,
  onRetry,
  onDismiss,
}: Readonly<{ id: string; onRetry: () => void; onDismiss: () => void }>) {
  const { t } = useTranslation('serverInstalls')
  const status = useSSHProvisionHostKey(id)
  const accept = useAcceptSSHProvisionHostKey(id)
  const [verified, setVerified] = useState('')
  const [error, setError] = useState('')
  const fail = (err: unknown) =>
    setError(err instanceof Error ? err.message : String(err))
  const gate = useStepUpGate(fail)
  const key = status.data
  const pending = key?.mismatch ? key.pending : undefined

  return (
    <>
      {key && pending ? (
        <div
          role="group"
          aria-label={t('hostKey.title')}
          className="grid gap-2 rounded-md bg-muted p-2 text-xs"
        >
          <p className="font-medium text-destructive">{t('hostKey.title')}</p>
          <p className="text-muted-foreground">{t('hostKey.body')}</p>
          <dl className="grid gap-1 font-mono">
            <div className="flex flex-wrap gap-2">
              <dt>{t('hostKey.pinned')}</dt>
              <dd className="break-all">{key.pinned}</dd>
            </div>
            <div className="flex flex-wrap gap-2">
              <dt>{t('hostKey.offered')}</dt>
              <dd className="break-all">{pending}</dd>
            </div>
          </dl>
          <label className="flex items-center gap-2">
            <Checkbox
              checked={verified === pending}
              onCheckedChange={(v) => setVerified(v === true ? pending : '')}
            />
            {t('hostKey.confirm')}
          </label>
          {error ? (
            <p role="alert" className="text-destructive">
              {error}
            </p>
          ) : null}
        </div>
      ) : null}
      <span className="flex flex-wrap gap-2">
        {pending ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            writeAction
            disabled={verified !== pending || accept.isPending}
            onClick={() => {
              setError('')
              void gate.guard(SSH_HOST_KEY_STEP_UP, async () => {
                await accept.mutateAsync(pending)
              })
            }}
          >
            {t('hostKey.accept')}
          </Button>
        ) : (
          <Button
            type="button"
            variant="outline"
            size="sm"
            writeAction
            onClick={onRetry}
          >
            {t('tryAgain')}
          </Button>
        )}
        <Button type="button" variant="outline" size="sm" onClick={onDismiss}>
          {t('dismiss')}
        </Button>
      </span>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('hostKey.stepUp')}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </>
  )
}
