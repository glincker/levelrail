import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { useBrand } from '../../hooks/useBrand'
import { appDeepLink, needsInsecureHttp } from '../../lib/appDeepLink'

/** OpenInAppButton offers the desktop app first, and says so when the address is plain http. */
export function OpenInAppButton({ serverUrl }: { serverUrl?: string }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const brand = useBrand()
  const url = serverUrl ?? window.location.origin
  const href = appDeepLink(url)
  return (
    <>
      {href ? (
        <a href={href} className={buttonVariants({ size: 'sm' })}>
          {t('connectCli.openInApp', { name: brand.Name })}
        </a>
      ) : null}
      {serverUrl && needsInsecureHttp(serverUrl) ? (
        <p role="note" className="flex gap-1.5 text-sm text-muted-foreground">
          <TriangleAlertGlassIcon
            aria-hidden="true"
            className="size-4 shrink-0 text-tone-warning"
          />
          {t('connectCli.plainHttp')}
        </p>
      ) : null}
    </>
  )
}

// ref: 128b6c599b87
