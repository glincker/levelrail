import { useTranslation } from 'react-i18next'
import type { AppVolume } from '../../types/appDetail'
import { VolumeLastBackup } from '../VolumeLastBackup'

/** Names each volume a delete destroys, with its last backup. */
export function DeleteVolumeList({
  app,
  volumes,
}: {
  app: string
  volumes: AppVolume[]
}) {
  const { t } = useTranslation('appFiles')
  if (volumes.length === 0) return null
  return (
    <div className="space-y-2 rounded-md border border-border p-3">
      <p className="text-xs font-medium text-destructive">
        {t('volumes.deletedList')}
      </p>
      <ul className="max-h-40 space-y-2 overflow-auto">
        {volumes.map((v) => (
          <li key={v.name}>
            <p className="font-mono text-xs break-all">
              {v.name}{' '}
              <span className="text-muted-foreground">{v.container_path}</span>
            </p>
            <VolumeLastBackup app={app} volume={v.name} />
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: ae3712a55aab
