import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { FolderGlassIcon } from '@thesvg/ui-react'
import type { NetworkShare } from '../../types/networkShare'

/** Shares of one NAS. An undefined list means the read has not succeeded, which must not look like "none". */
export function HostShares({ shares }: Readonly<{ shares?: NetworkShare[] }>) {
  const { t } = useTranslation('nas')
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-xs">
      <h3 className="font-medium">{t('shares.title')}</h3>
      {!shares ? (
        <p className="text-muted-foreground">{t('notLoaded')}</p>
      ) : shares.length === 0 ? (
        <p className="text-muted-foreground">{t('shares.none')}</p>
      ) : (
        <ul className="flex flex-wrap gap-1.5">
          {shares.map((s) => (
            <li
              key={s.id}
              className="flex min-w-0 items-center gap-1.5 rounded-md bg-(--glinr-surface-sunken) px-2 py-1 ring-1 ring-border"
            >
              <FolderGlassIcon
                aria-hidden="true"
                className="size-4 shrink-0 text-muted-foreground"
              />
              {s.name}
              <span className="font-mono break-all text-muted-foreground">
                {s.protocol === 'cifs' ? 'SMB' : 'NFS'} {s.remote_path}
              </span>
            </li>
          ))}
        </ul>
      )}
      <Link
        to="/settings/network-shares"
        className="rounded-sm underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        {t('shares.manage')}
      </Link>
    </div>
  )
}

// ref: b3d920ac7ac6
