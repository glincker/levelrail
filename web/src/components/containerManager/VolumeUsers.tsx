import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { SystemVolume } from '@/queries/systemVolumes'
import { VolumeLastBackup } from '../VolumeLastBackup'

const DB_PREFIX = 'database:'
const LINK = 'text-primary underline underline-offset-2'

/** Names what a volume belongs to, with links and each app's last backup. */
export function VolumeUsers({ volume }: { volume: SystemVolume }) {
  const { t } = useTranslation('containerManager')
  const database = volume.owner?.startsWith(DB_PREFIX)
    ? volume.owner.slice(DB_PREFIX.length)
    : null
  const apps = volume.used_by ?? []
  if (!database && apps.length === 0) return null
  return (
    <div className="space-y-2 rounded-md border border-border p-3 text-sm">
      <p className="text-xs font-medium">{t('users.title')}</p>
      {database ? (
        <Link
          to="/databases/$name/overview"
          params={{ name: database }}
          className={LINK}
        >
          {t('users.openDatabase', { name: database })}
        </Link>
      ) : null}
      <ul className="max-h-40 space-y-2 overflow-auto">
        {apps.map((app) => (
          <li key={app}>
            <p className="flex flex-wrap gap-x-4">
              <Link
                to="/apps/$name/volumes"
                params={{ name: app }}
                search={{ volume: volume.name }}
                className={LINK}
              >
                {t('users.openApp', { name: app })}
              </Link>
              <Link
                to="/apps/$name/volumes"
                params={{ name: app }}
                search={{ volume: volume.name }}
                hash="volume-backups"
                className={LINK}
              >
                {t('users.openBackups', { name: app })}
              </Link>
            </p>
            <VolumeLastBackup app={app} volume={volume.name} />
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 1de1e234fa02
