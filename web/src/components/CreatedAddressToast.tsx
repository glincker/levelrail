import { useTranslation } from 'react-i18next'
import { buttonVariants, Button } from '@/components/ui/button'
import { copyText } from '@/lib/clipboard'
import type { AppDetail } from '../types/appDetail'
import { useDomainUrl } from './overview/useAppUrl'

const DNS_FAILED = new Set(['error', 'conflict'])

/** The new app's address and whether DNS is set up, inside the create toast. */
export function CreatedAddressToast({ app }: { app: AppDetail }) {
  const { t } = useTranslation('appRows')
  const toUrl = useDomainUrl(Boolean(app.auto_domain))
  if (!app.auto_domain) return null
  const url = toUrl(app.auto_domain)
  const failed = app.dns ? DNS_FAILED.has(app.dns.dns) : false
  const link = buttonVariants({ variant: 'outline', size: 'sm' })
  return (
    <span className="flex flex-col gap-2">
      <span className="font-mono break-all">{app.auto_domain}</span>
      {app.dns?.message ? <span>{app.dns.message}</span> : null}
      <span className="flex flex-wrap gap-2">
        <a
          href={url}
          target="_blank"
          rel="noreferrer noopener"
          className={link}
        >
          {t('createdAddress.open')}
        </a>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            void copyText(url)
          }}
        >
          {t('createdAddress.copy')}
        </Button>
        {failed ? (
          <a
            href={`/apps/${encodeURIComponent(app.name)}/domains/${encodeURIComponent(app.auto_domain)}`}
            className={link}
          >
            {t('createdAddress.fixDns')}
          </a>
        ) : null}
      </span>
    </span>
  )
}

// ref: 37350c0672de
