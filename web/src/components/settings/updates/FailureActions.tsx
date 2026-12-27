import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CliCommandBox } from '@/components/newapp/CliCommandBox'
import { useIsRoot } from '@/hooks/useIsRoot'
import {
  useAttemptAction,
  type AttemptAction,
  type SelfUpgradeAttempt,
} from '@/queries/selfUpgrade'
import { activeClient } from '../../../lib/cliCommand'

export function FailureActions({ attempt }: { attempt: SelfUpgradeAttempt }) {
  const { t } = useTranslation('updates')
  const act = useAttemptAction()
  const isRoot = useIsRoot()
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
  const outcome = act.data?.outcome
  return (
    <div className="space-y-2 rounded-md border border-border bg-muted/30 p-3">
      <p className="text-sm font-medium">{t('selfUpgrade.failure.title')}</p>
      <p className="text-sm text-muted-foreground">
        {t(`selfUpgrade.failure.cause.${f.cause}`, {
          defaultValue: t('selfUpgrade.failure.cause.unknown'),
        })}
      </p>
      {buttons.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {buttons.map((b) => (
            <Button
              key={b.action}
              type="button"
              size="sm"
              variant={b.primary ? 'default' : 'outline'}
              disabled={act.isPending}
              onClick={() => act.mutate({ id: attempt.id, action: b.action })}
            >
              {b.label}
            </Button>
          ))}
        </div>
      ) : null}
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
          <CliCommandBox command={`${activeClient()} ${f.cli} ${attempt.id}`} />
        </div>
      ) : null}
    </div>
  )
}
