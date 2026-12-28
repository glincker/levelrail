import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PreviewApply } from '@/components/PreviewApply'
import { apiRequest } from '../lib/apiRequest'
import { appDetailQueryOptions } from '../queries/apps'

interface VolumeOwner {
  uid: number
  gid: number
  files: number
  files_truncated?: boolean
  target_uid: number
  target_gid: number
  needs_change: boolean
  previous_uid: number
  previous_gid: number
  restart_error?: string
  mixed_owners?: boolean
}

export function VolumeOwnerFix({ appName }: { appName: string }) {
  const app = useQuery(appDetailQueryOptions(appName))
  const volumes = app.data?.volumes ?? []
  return (
    <ul className="space-y-2">
      {volumes.map((v) => (
        <li key={v.name}>
          <OneVolume appName={appName} volume={v.name} />
        </li>
      ))}
    </ul>
  )
}

function OneVolume({ appName, volume }: { appName: string; volume: string }) {
  const { t } = useTranslation('hostFixes')
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/volumes/${encodeURIComponent(volume)}/owner`
  const options = { fallbackMessage: t('volume.failed') }
  const send = (uid?: number, gid?: number) =>
    apiRequest<VolumeOwner>(url, {
      ...options,
      method: 'POST',
      body: { confirm: true, uid, gid },
    })
  return (
    <PreviewApply<VolumeOwner>
      openLabel={t('volume.open', { volume })}
      applyLabel={t('volume.apply')}
      load={() => apiRequest<VolumeOwner>(url, options)}
      describe={(p) => (
        <p className="text-muted-foreground">
          {p.needs_change
            ? t('volume.plan', {
                uid: p.uid,
                gid: p.gid,
                targetUid: p.target_uid,
                targetGid: p.target_gid,
                files: p.files,
              })
            : t('volume.fine')}
          {p.needs_change && p.mixed_owners ? ` ${t('volume.mixed')}` : null}
        </p>
      )}
      canApply={(p) => p.needs_change && !p.mixed_owners}
      apply={() => send()}
      done={(r) => (
        <>
          <p>{t('volume.done')}</p>
          {r.restart_error ? (
            <p className="text-destructive">{r.restart_error}</p>
          ) : null}
          <PreviewApply<VolumeOwner>
            openLabel={t('volume.undo')}
            applyLabel={t('volume.apply')}
            load={() => Promise.resolve(r)}
            describe={(p) => (
              <p className="text-muted-foreground">
                {t('volume.undoPlan', {
                  uid: p.previous_uid,
                  gid: p.previous_gid,
                })}
              </p>
            )}
            canApply={() => true}
            apply={(p) => send(p.previous_uid, p.previous_gid)}
            done={() => <p>{t('volume.done')}</p>}
          />
        </>
      )}
    />
  )
}

// ref: 799d6d06eedf
