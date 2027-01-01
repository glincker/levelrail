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
    <Alert variant="warning" className="m-3 w-auto">
      <LockOpenGlassIcon size="1.4em" />
      <AlertTitle>{t('insecureBanner.title')}</AlertTitle>
      <AlertDescription>
        {t('insecureBanner.body')}{' '}
        <Link to="/settings/platform/https">{t('insecureBanner.action')}</Link>
      </AlertDescription>
    </Alert>
  )
}
