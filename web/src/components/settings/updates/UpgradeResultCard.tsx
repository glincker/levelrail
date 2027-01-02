import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { SelfUpgradeAttempt } from '../../../queries/selfUpgrade'
import { FailureActions } from './FailureActions'
import { UpgradePipeline } from './UpgradePipeline'

interface Props {
  attempt: SelfUpgradeAttempt
  verified: boolean
  releaseUrl: string | null | undefined
  onDismiss: () => void
}

// Steps that fail before anything on the host is replaced.
const UNTOUCHED_STEPS = new Set([
  'guard',
  'download',
  'verify_checksum',
  'verify_signature',
  'probe_binary',
  'backup',
  'migration_check',
  'stop',
])

// UpgradeResultCard is the compact, persistent outcome of the last finished
// upgrade; the stage timeline opens on demand.
export function UpgradeResultCard({
  attempt,
  verified,
  releaseUrl,
  onDismiss,
}: Props) {
  const { t } = useTranslation('updates')
  const [open, setOpen] = useState(false)
  const ok = attempt.outcome === 'succeeded'
  const time = new Date(attempt.finished_at || attempt.started_at)
  const params = {
    from: attempt.from_version,
    to: attempt.to_version,
    time: formatDateTime(time),
    reason: attempt.error || attempt.failed_step,
  }
  const warnings = attempt.steps.flatMap((s) => s.warnings ?? [])
  // A failed rollback leaves the service in an unknown state, whichever step started it.
  const untouched =
    !ok &&
    attempt.outcome !== 'rolled_back' &&
    UNTOUCHED_STEPS.has(attempt.failed_step) &&
    !attempt.steps.some((s) => s.name === 'rollback' && s.status === 'failed')
  let line: string
  if (ok)
    line = t(
      verified ? 'result.succeeded' : 'result.succeededUnverified',
      params,
    )
  else if (attempt.outcome === 'rolled_back')
    line = t('result.rolledBack', params)
  else line = t('result.failed', params)

  return (
    <section
      aria-label={line}
      className={cn(
        'space-y-3 rounded-md border p-3 text-sm',
        ok
          ? 'border-success/30 bg-success/10'
          : 'border-destructive/30 bg-destructive/5',
      )}
    >
      <div className="flex items-start gap-2">
        {ok ? (
          <CircleCheckGlassIcon
            className="mt-0.5 size-5 shrink-0 text-success"
            aria-hidden
          />
        ) : (
          <CircleAlertGlassIcon
            className="mt-0.5 size-5 shrink-0 text-destructive"
            aria-hidden
          />
        )}
        <p className="min-w-0 flex-1" role="status">
          {line}
        </p>
      </div>
      {warnings.length > 0 ? (
        <div className="space-y-1 rounded-md border border-warning/30 bg-warning/10 p-2">
          <p className="font-medium">{t('result.warnings.title')}</p>
          <ul className="list-disc space-y-1 pl-5">
            {warnings.map((w) => (
              <li key={w.check} className="break-words">
                {t(`result.warnings.${w.check}`, {
                  defaultValue: t('result.warnings.other'),
                })}
                <span className="block text-xs text-muted-foreground">
                  {w.detail}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {attempt.database_restored ? (
        <p className="text-muted-foreground">
          {t('result.databaseRestored', {
            count: attempt.rolled_back_minutes ?? 0,
          })}
        </p>
      ) : null}
      {untouched ? (
        <p>{t('progress.untouched', { version: attempt.from_version })}</p>
      ) : null}
      {!ok && !attempt.failure ? (
        <p className="text-muted-foreground">{t('progress.nextAction')}</p>
      ) : null}
      {!ok ? <FailureActions attempt={attempt} /> : null}
      <div className="flex flex-wrap gap-3 text-xs">
        {ok && releaseUrl ? (
          <a
            className="text-primary underline underline-offset-2"
            href={releaseUrl}
            target="_blank"
            rel="noreferrer"
          >
            {t('result.notes')}
          </a>
        ) : null}
        <button
          type="button"
          aria-expanded={open}
          className="text-primary underline underline-offset-2"
          onClick={() => setOpen((v) => !v)}
        >
          {open ? t('result.hideDetails') : t('result.details')}
        </button>
        <button
          type="button"
          className="text-muted-foreground underline underline-offset-2"
          onClick={onDismiss}
        >
          {t('result.dismiss')}
        </button>
      </div>
      {open ? (
        <UpgradePipeline
          target={attempt.to_version}
          plannedSteps={[]}
          attempt={attempt}
          startedAt={null}
          reconnecting={false}
          showReload={false}
        />
      ) : null}
    </section>
  )
}
