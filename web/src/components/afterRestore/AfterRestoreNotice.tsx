import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '@/lib/apiError'
import { formatDateTime } from '@/lib/formatDate'
import { useAfterRestore } from '../../queries/afterRestore'

const AfterRestoreDialog = lazy(() => import('./AfterRestoreDialog'))

/** Shown while a restore holds clean up back: what runs here that the backup does not know. */
export default function AfterRestoreNotice() {
  const { t } = useTranslation('afterRestore')
  const { data, error, refetch } = useAfterRestore()
  const [open, setOpen] = useState(false)

  const hidden =
    error instanceof ApiError && (error.status === 403 || error.status === 404)
  if (!data && error && !hidden) {
    return (
      <LoadError
        title={t('loadError')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  // A caller who may not review still reads the reason on the card itself.
  if (!data || data.state === '' || (data.state === 'closed' && !open)) {
    return null
  }
  const main = data.items.filter((i) => i.main)
  const databases = main.filter((i) => i.database).length
  const apps = main.length - databases
  const counts = [
    apps > 0 ? t('apps', { count: apps }) : '',
    databases > 0 ? t('databases', { count: databases }) : '',
  ].filter(Boolean)

  return (
    <Alert variant="warning">
      <TriangleAlertGlassIcon aria-hidden="true" />
      <AlertTitle>
        {counts.length > 0 ? counts.join(', ') : t('title')}
      </AlertTitle>
      <AlertDescription className="space-y-2">
        <p>
          {data.state === 'unreadable'
            ? t('unreadable')
            : data.items.length > 0
              ? t('intro')
              : t('empty')}
        </p>
        <p className="text-xs text-muted-foreground">
          {data.backup_at
            ? t('backup', { time: formatDateTime(data.backup_at) })
            : t('backupUnknown')}
        </p>
        <Button type="button" size="sm" onClick={() => setOpen(true)}>
          {t('review')}
        </Button>
        {open ? (
          <Suspense fallback={null}>
            <AfterRestoreDialog review={data} onClose={() => setOpen(false)} />
          </Suspense>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: cd30c8406fce
