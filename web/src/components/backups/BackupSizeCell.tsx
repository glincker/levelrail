import { useTranslation } from 'react-i18next'
import type { BackupHistoryRecord } from '../../types/backupHistory'
import { formatBytes } from '../../lib/format'
import { Badge } from '../ui/badge'

export function BackupSizeCell({ record }: { record: BackupHistoryRecord }) {
  const { t } = useTranslation('backups')
  return (
    <span className="flex flex-wrap items-center gap-1.5 text-muted-foreground">
      {record.status === 'running' ? '-' : formatBytes(record.size_bytes)}
      {record.empty ? (
        <Badge variant="warning" title={t('emptyBackup.hint')}>
          {t('emptyBackup.badge')}
        </Badge>
      ) : null}
      {record.shrunk_percent ? (
        <Badge variant="warning" title={t('sizeDrop.hint')}>
          {t('sizeDrop.badge', { percent: record.shrunk_percent })}
        </Badge>
      ) : null}
    </span>
  )
}

// ref: 52beb8f3fb88
