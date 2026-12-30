import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'

export function PendingApprovalNotice() {
  const { t } = useTranslation('common')
  return (
    <Alert>
      <ClockGlassIcon size="1.4em" className="text-tone-warning" />
      <AlertDescription>
        <p>{t('held.message')}</p>
        <Link to="/approvals" className="font-medium underline">
          {t('held.link')}
        </Link>
      </AlertDescription>
    </Alert>
  )
}

// ref: 5cf1122ccec6
