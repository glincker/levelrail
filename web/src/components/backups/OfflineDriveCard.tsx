import { formatDateTime } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import {
  useOfflineDrive,
  useOfflineDriveAction,
} from '../../queries/offlineDrive'

export function OfflineDriveCard() {
  const { t } = useTranslation('offlineDrive')
  const drive = useOfflineDrive()
  const approve = useOfflineDriveAction('approve')
  const sync = useOfflineDriveAction('sync')
  const data = drive.data
  if (!data) return null
  const error = approve.error ?? sync.error
  return (
    <section className="space-y-2 rounded-lg border p-4 text-sm">
      <h2 className="font-medium">{t('title')}</h2>
      {data.path === '' ? (
        <p className="text-muted-foreground">{t('unset')}</p>
      ) : (
        <>
          <p className="break-all">
            {data.path}
            {data.mount_source ? ` (${data.mount_source})` : ''}
          </p>
          <p className="text-muted-foreground">
            {data.present
              ? data.approved
                ? t('ready', { count: data.inventory?.copies ?? 0 })
                : t('unapproved')
              : (data.problem ?? t('absent'))}
          </p>
          {data.last_seen ? (
            <p className="text-muted-foreground">
              {t('lastSeen', {
                when: formatDateTime(data.last_seen),
              })}
            </p>
          ) : null}
          {error ? <ApiErrorAlert error={error} /> : null}
          {data.present && data.approved ? (
            <Button
              type="button"
              size="sm"
              disabled={sync.isPending}
              onClick={() => {
                sync.mutate(undefined)
              }}
            >
              {sync.isSuccess ? t('requested') : t('sync')}
            </Button>
          ) : (
            <Button
              type="button"
              size="sm"
              disabled={approve.isPending}
              onClick={() => {
                approve.mutate(undefined)
              }}
            >
              {t('approve')}
            </Button>
          )}
        </>
      )}
    </section>
  )
}

// ref: 2610bf9ccdef
