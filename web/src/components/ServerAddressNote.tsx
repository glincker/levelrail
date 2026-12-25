import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { useServerBase } from '../lib/serverAddress'
import { DASHBOARD_URL_ANCHOR } from '../queries/dashboardUrl'

/** ServerAddressNote warns that a copied command points at an address that may not last. */
export function ServerAddressNote() {
  const { t } = useTranslation('common')
  const signedIn = useAuthUsername() !== null
  const { base, known } = useServerBase()
  if (known) return null
  return (
    <p className="border-l-2 border-tone-info-border pl-2 text-xs break-words text-muted-foreground">
      {t('serverAddress.note', { host: new URL(base).host })}{' '}
      {signedIn ? (
        <Link
          to="/settings/platform/addresses"
          hash={DASHBOARD_URL_ANCHOR}
          className="text-foreground underline underline-offset-4"
        >
          {t('serverAddress.setDomain')}
        </Link>
      ) : (
        t('serverAddress.setDomain')
      )}
    </p>
  )
}

// ref: 9746edd4253d
