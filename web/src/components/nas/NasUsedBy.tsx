import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ArchiveGlassIcon, FolderGlassIcon } from '@thesvg/ui-react'
import { SectionCard } from '@/components/ui/section-card'
import type { BackupTarget } from '../../types/backupTarget'
import type { NetworkShare } from '../../types/networkShare'

const LINK =
  'text-sm underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring'

// undefined lists mean the read has not succeeded, which must not look like "none".
export function NasUsedBy({
  shares,
  targets,
}: Readonly<{ shares?: NetworkShare[]; targets?: BackupTarget[] }>) {
  const { t } = useTranslation('nas')
  const ids = new Set(shares?.map((s) => s.id))
  const backups =
    shares && targets
      ? targets.filter((b) => b.share_id && ids.has(b.share_id))
      : undefined
  return (
    <div className="grid gap-(--glinr-page-gap) md:grid-cols-2">
      <SectionCard
        icon={<FolderGlassIcon />}
        title={t('shares.title')}
        actions={
          <Link to="/settings/network-shares" className={LINK}>
            {t('shares.manage')}
          </Link>
        }
      >
        {!shares ? (
          <p className="text-sm text-muted-foreground">{t('notLoaded')}</p>
        ) : shares.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('shares.none')}</p>
        ) : (
          <ul className="divide-y divide-border">
            {shares.map((s) => (
              <li key={s.id} className="py-2">
                <p className="font-medium">{s.name}</p>
                <p className="font-mono text-xs break-all text-muted-foreground">
                  {s.protocol === 'cifs' ? 'SMB' : 'NFS'} {s.remote_path}
                </p>
              </li>
            ))}
          </ul>
        )}
      </SectionCard>
      <SectionCard
        icon={<ArchiveGlassIcon />}
        title={t('backups.title')}
        actions={
          <Link to="/settings/backup-targets" className={LINK}>
            {t('backups.manage')}
          </Link>
        }
      >
        {!backups ? (
          <p className="text-sm text-muted-foreground">{t('notLoaded')}</p>
        ) : backups.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('backups.none')}</p>
        ) : (
          <ul className="divide-y divide-border">
            {backups.map((b) => (
              <li key={b.id} className="py-2">
                <p className="font-medium">{b.name}</p>
                <p className="font-mono text-xs break-all text-muted-foreground">
                  {shares?.find((s) => s.id === b.share_id)?.name}/{b.bucket}
                </p>
              </li>
            ))}
          </ul>
        )}
      </SectionCard>
    </div>
  )
}
