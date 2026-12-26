import { useTranslation } from 'react-i18next'
import {
  controlPlaneBackupDownloadUrl,
  useControlPlaneBackups,
} from '../../queries/controlPlaneBackups'

// Rotation can prune the file, so link only to a backup the server still lists.
export function UpgradeBackupLink({ name }: { name: string }) {
  const { t } = useTranslation('updates')
  const { data } = useControlPlaneBackups()
  if (!Array.isArray(data)) return null
  if (!data.some((b) => b.name === name)) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('upgradeHistory.backupPruned', { name })}
      </span>
    )
  }
  return (
    <a
      href={controlPlaneBackupDownloadUrl(name)}
      download
      className="text-xs text-primary hover:underline"
    >
      {t('upgradeHistory.backupDownload')}
    </a>
  )
}

// ref: ea86468a4c12
