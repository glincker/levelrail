import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  KeyGlassIcon,
  ScrollGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { useAppUrls } from '../../queries/appUrls'
import type { AppDetail } from '../../types/appDetail'
import { directUrl } from '../../lib/firstApp'
import { useDomainUrl } from '../overview/useAppUrl'
import { TemplateDeployProgress } from './TemplateDeployProgress'
import { AppAccessDetailsDialog } from './AppAccessDetails'
import { hasTemplateAccess } from './templateAccess'

/** Landing strip after a template install: live stack progress and the address to open. */
export default function JustInstalledBanner({
  app,
  stackId,
  onDismiss,
}: {
  app: AppDetail
  stackId: string
  onDismiss: () => void
}) {
  const { t } = useTranslation('templates')
  const urls = useAppUrls(app.name)
  const toUrl = useDomainUrl()
  const host = app.domains?.[0]
  const address = host ? toUrl(host) : directUrl(urls.data)
  const [accessOpen, setAccessOpen] = useState(false)

  return (
    <section
      aria-labelledby="just-installed"
      className="min-w-0 space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex items-start justify-between gap-2">
        <h2 id="just-installed" className="text-sm font-semibold">
          {t('installed.title', { name: stackId })}
        </h2>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-label={t('installed.dismiss')}
          onClick={onDismiss}
        >
          <XGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      </div>
      <TemplateDeployProgress appId={stackId} onNavigate={onDismiss} />
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {address ? (
          <a
            href={address}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({ size: 'sm' })}
          >
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
            {t('installed.open')}
          </a>
        ) : null}
        {hasTemplateAccess(app) ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setAccessOpen(true)
            }}
          >
            <KeyGlassIcon size="1.4em" aria-hidden="true" />
            {t('access.title')}
          </Button>
        ) : null}
        <Link
          to="/apps/$name/logs"
          params={{ name: app.name }}
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          <ScrollGlassIcon size="1.4em" aria-hidden="true" />
          {t('result.viewLogs')}
        </Link>
        <TruncatedText
          text={address || t('result.addressPending')}
          className="font-mono text-xs text-muted-foreground"
        />
      </div>
      {accessOpen ? (
        <AppAccessDetailsDialog app={app} open onOpenChange={setAccessOpen} />
      ) : null}
    </section>
  )
}
