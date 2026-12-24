import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { useAppWakeHold } from '../../queries/appSleep'
import { wakeHoldText } from './sleepSummary'

/** WakeHoldBanner explains why a sleeping app stays down until someone acts. */
export function WakeHoldBanner({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('sleepHistory')
  const hold = useAppWakeHold(appName)
  if (!hold) return null
  return (
    <Alert variant="warning">
      <LockGlassIcon size="1.4em" aria-hidden="true" />
      <AlertTitle>{t('page.hold.title')}</AlertTitle>
      <AlertDescription>{wakeHoldText(t, hold)}</AlertDescription>
    </Alert>
  )
}

// ref: bea65824a39b
