import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RelativeTime } from '@/components/kit'
import { engineHasBackups } from '@/lib/databaseCatalog'
import { useBackupHealth } from '../../../queries/backupProtection'
import type { DatabaseListEntry } from '../../../types/databaseDetail'

const LINK = 'relative z-10 w-fit hover:underline'

// Last backup outcome per row; one health request is shared by every row.
export default function BackupCell({
  database,
}: Readonly<{ database: DatabaseListEntry }>) {
  const { t } = useTranslation(['dbDaily', 'databases'])
  const health = useBackupHealth()
  if (database.external || !engineHasBackups(database.engine)) {
    return <span className="text-xs text-muted-foreground">-</span>
  }
  const row = health.data?.resources.find(
    (r) => r.kind === 'database' && r.resource_name === database.name,
  )
  const failed = row?.last_attempt?.status === 'failed'
  const onLabel = database.backup_paused
    ? t('databases:list.backupsPaused')
    : t('databases:list.backupsOn')
  const schedule = database.backup_schedule
    ? onLabel
    : t('databases:list.backupsOff')
  return (
    <span className="flex flex-col text-xs">
      <Link
        to="/databases/$name/overview"
        params={{ name: database.name }}
        hash="backups"
        title={failed ? row.last_attempt?.error : database.backup_schedule}
        className={`${LINK} ${failed ? 'font-medium text-destructive' : 'text-foreground'}`}
      >
        {failed ? (
          t('backup.failed')
        ) : row?.last_backup ? (
          <>
            {t('backup.done')} <RelativeTime at={row.last_backup.at} />
          </>
        ) : row ? (
          t('backup.none')
        ) : (
          schedule
        )}
      </Link>
      {row ? <span className="text-muted-foreground">{schedule}</span> : null}
    </span>
  )
}

// ref: 134b29e3d4b2
