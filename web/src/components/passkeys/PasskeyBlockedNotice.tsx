import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import type { PasskeyBlock } from '@/lib/passkeyHost'
import { DASHBOARD_URL_ANCHOR } from '@/queries/dashboardUrl'

export function PasskeyBlockedNotice({
  reason,
  rpId = '',
}: {
  reason: PasskeyBlock
  rpId?: string
}) {
  const { t } = useTranslation('passkeys')
  return (
    <Alert>
      <TriangleAlertGlassIcon
        className="text-tone-warning"
        size="1.7em"
        aria-hidden="true"
      />
      <AlertTitle>{t('blocked.title')}</AlertTitle>
      <AlertDescription className="space-y-1">
        <p className="break-words">
          {t(`blocked.${reason}`, { rpId, host: window.location.hostname })}
        </p>
        <Link
          to="/settings/platform/addresses"
          hash={DASHBOARD_URL_ANCHOR}
          className="underline underline-offset-4"
        >
          {t('blocked.link')}
        </Link>
      </AlertDescription>
    </Alert>
  )
}
