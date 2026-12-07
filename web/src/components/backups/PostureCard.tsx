import { useTranslation } from 'react-i18next'
import { Skeleton } from '@/components/ui/skeleton'
import { useBackupPosture } from '../../queries/backupCoverage'

function span(seconds: number | undefined): string | null {
  if (seconds === undefined) return null
  if (seconds < 90) return `${seconds}s`
  if (seconds < 5400) return `${Math.round(seconds / 60)}m`
  if (seconds < 172800) return `${Math.round(seconds / 3600)}h`
  return `${Math.round(seconds / 86400)}d`
}

/** PostureCard shows the measured data at risk and restore time of the fleet. */
export function PostureCard() {
  const { t } = useTranslation('backups')
  const posture = useBackupPosture()
  if (posture.isError) return null
  if (!posture.data) return <Skeleton className="h-20 w-full" />
  const {
    summary,
    target_rpo_hours: rpoTarget,
    target_rto_minutes: rtoTarget,
  } = posture.data
  const rpo = span(summary.worst_rpo_seconds)
  const rto = span(summary.worst_rto_seconds)
  return (
    <section
      className="space-y-3 rounded-lg border border-border p-4"
      aria-labelledby="posture-title"
    >
      <div>
        <h2 id="posture-title" className="text-base font-medium">
          {t('posture.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('posture.description')}
        </p>
      </div>
      <dl className="grid gap-4 sm:grid-cols-2">
        <div>
          <dt className="text-sm text-muted-foreground">{t('posture.rpo')}</dt>
          <dd className="text-2xl font-semibold">
            {rpo ?? t('posture.notMeasured')}
          </dd>
        </div>
        <div>
          <dt className="text-sm text-muted-foreground">{t('posture.rto')}</dt>
          <dd className="text-2xl font-semibold">
            {rto ?? t('posture.notMeasured')}
          </dd>
        </div>
      </dl>
      {summary.over_target > 0 ? (
        <p className="text-sm text-tone-danger">
          {t('posture.overTarget', { count: summary.over_target })}
        </p>
      ) : null}
      {summary.unprotected > 0 ? (
        <p className="text-sm text-tone-warning">
          {t('posture.unprotected', { count: summary.unprotected })}
        </p>
      ) : null}
      {rpoTarget === 0 && rtoTarget === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('posture.targetsHint')}
        </p>
      ) : null}
    </section>
  )
}
