import { useTranslation } from 'react-i18next'
import { LogOutGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { SessionEndReason } from '../../lib/sessionEndReason'

export function SessionEndedNotice({ reason }: { reason?: SessionEndReason }) {
  const { t } = useTranslation('common')
  return (
    <Alert role="status">
      <LogOutGlassIcon size="1.4em" />
      <AlertDescription>
        {t(`sessionEnded.${reason ?? 'notice'}`)}
      </AlertDescription>
    </Alert>
  )
}

// ref: 5478444d645d
