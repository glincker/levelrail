import { useTranslation } from 'react-i18next'
import { useBackupCoverage } from '../queries/backupCoverage'
import { formatRelativeTime } from '../lib/relativeTime'
import { LoadError } from './LoadError'

/** When one app volume was last backed up. A failed read says so, never "no backup". */
export function VolumeLastBackup({
  app,
  volume,
}: {
  app: string
  volume: string
}) {
  const { t } = useTranslation('appFiles')
  const { data, isError, error, refetch } = useBackupCoverage()
  const row = data?.resources.find(
    (r) => r.kind === 'volume' && r.app_name === app && r.name === volume,
  )
  if (!isError && !row) return null
  if (!row)
    return (
      <div className="text-xs text-muted-foreground">
        <LoadError
          title={t('volumes.lastBackupUnknown')}
          error={error}
          onRetry={() => void refetch()}
        />
      </div>
    )
  return (
    <p className="text-xs text-muted-foreground">
      {row.last_backup_at
        ? t('volumes.lastBackup', {
            when: formatRelativeTime(row.last_backup_at),
          })
        : t('volumes.lastBackupNone')}
    </p>
  )
}

// ref: f894319358b8
