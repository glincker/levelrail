import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  ExternalLinkGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { copyText } from '@/lib/clipboard'
import type { AppDetail } from '../../types/appDetail'
import { useAppUrl } from '../overview/useAppUrl'
import { useDeployDetailT } from './useDeployDetailT'

/** Where the finished deploy can be reached, also for apps without a domain. */
export default function DeployLiveUrl({ app }: { app: AppDetail }) {
  const { t } = useDeployDetailT()
  const url = useAppUrl(app)
  const [copied, setCopied] = useState(false)
  if (!url) return null

  return (
    <section
      aria-label={t('liveUrl.title')}
      className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-tone-success/40 bg-card p-3"
    >
      <p className="text-sm font-medium text-foreground">
        {t('liveUrl.title')}
      </p>
      <a
        href={url}
        target="_blank"
        rel="noreferrer"
        className="flex min-w-0 items-center gap-1.5 font-mono text-sm break-all underline underline-offset-2"
      >
        {url}
        <ExternalLinkGlassIcon className="size-5 shrink-0" aria-hidden="true" />
      </a>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          void copyText(url, () => {
            setCopied(true)
            window.setTimeout(() => {
              setCopied(false)
            }, 1500)
          })
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-5" data-icon="inline-start" />
        ) : (
          <CopyGlassIcon className="size-5" data-icon="inline-start" />
        )}
        {t(copied ? 'runActions.copied' : 'liveUrl.copy')}
      </Button>
      {app.domains?.length ? null : (
        <Link
          to="/apps/$name/domains"
          params={{ name: app.name }}
          className="text-sm text-muted-foreground underline underline-offset-2"
        >
          {t('liveUrl.addDomain')}
        </Link>
      )}
    </section>
  )
}

// ref: ef802b5ade76
