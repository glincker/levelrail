import { Link } from '@tanstack/react-router'
import { LockOpenGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { isInsecureRemoteConnection } from '../lib/connection'

// Shown on every page while the dashboard is served over plain HTTP.
// Deliberately not dismissible: the risk persists until HTTPS is set up.
export function InsecureConnectionBanner() {
  const { t } = useTranslation('common')
  if (!isInsecureRemoteConnection(window.location)) {
    return null
  }
  return (
    <Alert className="rounded-none border-x-0 border-t-0 border-tone-warning-border bg-tone-warning-soft text-tone-warning">
      <LockOpenGlassIcon size="1.4em" />
      <AlertTitle>{t('insecureBanner.title')}</AlertTitle>
      <AlertDescription>
        {t('insecureBanner.body')}{' '}
        <Link to="/settings/platform/https">{t('insecureBanner.action')}</Link>
      </AlertDescription>
    </Alert>
  )
}
