import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { CliCommandBox } from '@/components/newapp/CliCommandBox'
import { useIsRoot } from '@/hooks/useIsRoot'
import {
  useAttemptAction,
  useStartingUpgrade,
  type AttemptAction,
  type SelfUpgradeAttempt,
} from '@/queries/selfUpgrade'
import { DATA_DELETING_FIX_IDS } from '@/queries/fixit'
import { activeClient } from '../../../lib/cliCommand'

export function FailureActions({ attempt }: { attempt: SelfUpgradeAttempt }) {
  const { t } = useTranslation('updates')
  const act = useAttemptAction()
  const isRoot = useIsRoot()
  const starting = useStartingUpgrade() !== null
  const [confirmSkip, setConfirmSkip] = useState(false)
  const [confirmRollback, setConfirmRollback] = useState(false)
  const [confirmCleanup, setConfirmCleanup] = useState(false)
  const { t: tFix } = useTranslation('fixit')
  const f = attempt.failure
  // The attempt actions are root-only on the server, so other users see no buttons.
  if (!f || !isRoot) return null
  const buttons: { action: AttemptAction; label: string; primary: boolean }[] =
    []
  if (f.primary === 'cleanup' && f.fix_id) {
    buttons.push({
      action: 'fix',
      label: t('selfUpgrade.failure.fix'),
      primary: true,
    })
  }
  if (f.retryable) {
    buttons.push({
      action: 'retry',
      label: t('selfUpgrade.failure.retry'),
      primary: f.primary === 'retry',
    })
  }
  if (f.rollbackable) {
    buttons.push({
      action: 'rollback',
      label: t('selfUpgrade.failure.rollback'),
      primary: f.primary === 'rollback',
    })
  }
  const canSkipCheck = f.cause === 'restore_check_failed' && f.retryable
  // The same check fails again unless the server saw a passing fault, so lead with the other action.
  const leadWithSkip = canSkipCheck && f.primary !== 'retry'
  const outcome = act.data?.outcome
  return (
    <div className="space-y-2 rounded-md border border-border bg-muted/30 p-3">
      <p className="text-sm font-medium">{t('selfUpgrade.failure.title')}</p>
      <p className="text-sm text-muted-foreground">
        {t(`selfUpgrade.failure.cause.${f.cause}`, {
          defaultValue: t('selfUpgrade.failure.cause.unknown'),
        })}
      </p>
      {buttons.length > 0 || canSkipCheck ? (
        <div className="flex flex-wrap gap-2">
          {buttons.map((b) => (
            <Button
              key={b.action}
              type="button"
              size="sm"
              variant={b.primary ? 'default' : 'outline'}
              disabled={act.isPending || starting}
              onClick={() => {
                // A restore drops newer data, so it always asks first.
                if (b.action === 'rollback') setConfirmRollback(true)
                else if (
                  b.action === 'fix' &&
                  DATA_DELETING_FIX_IDS.has(f.fix_id ?? '')
                )
                  setConfirmCleanup(true)
                else act.mutate({ id: attempt.id, action: b.action })
              }}
            >
              {b.label}
            </Button>
          ))}
          {canSkipCheck ? (
            <Button
              type="button"
              size="sm"
              variant={leadWithSkip ? 'default' : 'outline'}
              disabled={act.isPending || starting}
              onClick={() => setConfirmSkip(true)}
            >
              {t('selfUpgrade.failure.skipCheck')}
            </Button>
          ) : null}
        </div>
      ) : null}
      <ConfirmDialog
        open={confirmCleanup}
        onOpenChange={setConfirmCleanup}
        tone="destructive"
        title={tFix('confirmDelete.title')}
        description={tFix('confirmDelete.body')}
        confirmLabel={tFix('apply')}
        pending={act.isPending || starting}
        onConfirm={() => {
          setConfirmCleanup(false)
          act.mutate({ id: attempt.id, action: 'fix', confirm: true })
        }}
      />
      <ConfirmDialog
        open={confirmRollback}
        onOpenChange={setConfirmRollback}
        tone="destructive"
        title={t('selfUpgrade.failure.rollbackTitle', {
          version: attempt.from_version,
        })}
        description={t('selfUpgrade.failure.rollbackBody')}
        confirmLabel={t('selfUpgrade.failure.rollback')}
        focusCancel
        pending={act.isPending || starting}
        onConfirm={() => {
          setConfirmRollback(false)
          act.mutate({ id: attempt.id, action: 'rollback' })
        }}
      />
      <ConfirmDialog
        open={confirmSkip}
        onOpenChange={setConfirmSkip}
        title={t('selfUpgrade.failure.skipCheckTitle')}
        description={t('selfUpgrade.failure.skipCheckBody')}
        confirmLabel={t('selfUpgrade.failure.skipCheck')}
        focusCancel
        pending={act.isPending || starting}
        onConfirm={() => {
          setConfirmSkip(false)
          act.mutate({
            id: attempt.id,
            action: 'retry',
            skipRestoreCheck: true,
          })
        }}
      />
      {act.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {act.error.message}
        </p>
      ) : null}
      {act.isSuccess ? (
        <p role="status" className="text-xs text-muted-foreground">
          {outcome === 'fixed'
            ? t('selfUpgrade.failure.fixed')
            : outcome
              ? t('selfUpgrade.failure.stillFailing')
              : t('selfUpgrade.failure.started')}
        </p>
      ) : null}
      {f.cli ? (
        <div className="space-y-1 text-xs text-muted-foreground">
          <p className="font-medium">{t('selfUpgrade.failure.cliSummary')}</p>
          <p>{t('selfUpgrade.failure.cliHint')}</p>
          <CliCommandBox
            command={`${activeClient()} ${f.cli} ${attempt.id}${leadWithSkip ? ' --skip-restore-check' : ''}${f.cli === 'upgrade rollback' ? ' --yes' : ''}`}
          />
        </div>
      ) : null}
    </div>
  )
}
