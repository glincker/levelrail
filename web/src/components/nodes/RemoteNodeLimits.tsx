import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'

// Says what a second server does not do yet, so no card is silently missing.
export function RemoteNodeLimits() {
  const { t } = useTranslation('nodes')
  return (
    <Alert>
      <TriangleAlertGlassIcon className="size-4" />
      <AlertDescription>
        <p className="font-medium">{t('remoteLimits.title')}</p>
        <p>{t('remoteLimits.body')}</p>
      </AlertDescription>
    </Alert>
  )
}

// ref: c6062f44b9a9
