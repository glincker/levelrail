import { useTranslation } from 'react-i18next'
import { useControlPlaneBackupStatus } from '../queries/controlPlaneBackups'
import { formatDateTime } from '@/lib/formatDate'

// Plain-language view of the local backup rotation: how many copies are kept,
// whether there is room for the next one, and when the next clean up happens.
export function ControlPlaneRotationStatus() {
  const { t } = useTranslation('settings')
  const { data: st } = useControlPlaneBackupStatus()
  if (!st || st.kept_count === undefined) return null
  const floor = st.min_free_mb ?? 0
  const low = st.free_mb !== undefined && floor > 0 && st.free_mb < floor
  const nextRun =
    st.schedule_off || !st.next_run_at
      ? t('cpBackupStatus.off')
      : formatDateTime(new Date(st.next_run_at))
  const pending = st.prune_pending ?? 0
  return (
    <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
      <div className="min-w-0 rounded-lg bg-tone-info-soft px-3 py-2">
        <dt className="text-xs text-muted-foreground">
          {t('cpBackupStatus.kept')}
        </dt>
        <dd className="text-sm text-foreground">
          {st.kept_count} / {st.retain}
        </dd>
      </div>
      <div
        className={`min-w-0 rounded-lg px-3 py-2 ${low ? 'bg-tone-warning-soft' : 'bg-tone-success-soft'}`}
      >
        <dt className="text-xs text-muted-foreground">
          {t('cpBackupStatus.free')}
        </dt>
        <dd className="text-sm break-words text-foreground">
          {st.free_mb === undefined
            ? t('cpBackupStatus.none')
            : t('cpBackupStatus.freeValue', { free: st.free_mb, floor })}
          {low ? (
            <span className="block text-xs">{t('cpBackupStatus.freeLow')}</span>
          ) : null}
        </dd>
      </div>
      <div className="min-w-0 rounded-lg bg-tone-info-soft px-3 py-2">
        <dt className="text-xs text-muted-foreground">
          {t('cpBackupStatus.nextRun')}
        </dt>
        <dd className="text-sm break-words text-foreground">{nextRun}</dd>
      </div>
      <div className="min-w-0 rounded-lg bg-tone-info-soft px-3 py-2">
        <dt className="text-xs text-muted-foreground">
          {t('cpBackupStatus.nextPrune')}
        </dt>
        <dd className="text-sm break-words text-foreground">
          {pending > 0
            ? t('cpBackupStatus.prunePending', { count: pending })
            : t('cpBackupStatus.nothingToPrune')}
        </dd>
      </div>
    </dl>
  )
}
