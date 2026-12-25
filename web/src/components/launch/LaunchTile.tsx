import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  PackageGlassIcon,
  SettingsGlassIcon,
} from '@thesvg/ui-react'
import { liveUrl } from '../../lib/firstApp'
import { logoIdForImage } from '../../lib/imageLogo'
import { appNetworkQueryOptions } from '../../queries/appNetwork'
import type { AppListEntry } from '../../types/appDetail'
import { AppStatusText } from '../apps/AsleepStatus'
import { TemplateLogo } from '../TemplateLogo'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { useDomainUrl } from '../overview/useAppUrl'

export function LaunchTile({
  app,
  hidden = false,
  controls,
}: Readonly<{
  app: AppListEntry
  hidden?: boolean
  // Replaces the open and manage links while the launcher is being arranged.
  controls?: ReactNode
}>) {
  const { t } = useTranslation('launch')
  // Only apps without a domain need the extra read for their automatic URL.
  const { data: network } = useQuery({
    ...appNetworkQueryOptions(app.name),
    enabled: !app.domains?.length,
  })
  const toUrl = useDomainUrl(Boolean(app.domains?.length))
  const url = liveUrl(app, network, window.location.hostname, toUrl)
  const address = url?.replace(/^https?:\/\//, '').replace(/\/$/, '')
  return (
    <li
      className={cn(
        'relative flex min-w-0 items-center gap-3 rounded-xl border border-border bg-card p-3 transition-colors hover:bg-muted/50 motion-reduce:transition-none',
        hidden && 'border-dashed bg-transparent',
      )}
    >
      <span className="flex size-12 shrink-0 items-center justify-center rounded-xl bg-muted text-muted-foreground">
        <TemplateLogo
          id={logoIdForImage(app.image) ?? ''}
          className="size-7"
          fallback={<PackageGlassIcon className="size-7" aria-hidden="true" />}
        />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <TruncatedText
          as="span"
          text={app.name}
          className="truncate text-sm font-medium text-foreground"
        />
        <AppStatusText app={app} />
        <TruncatedText
          as="span"
          text={address ?? t('noAddress')}
          className="truncate text-xs text-muted-foreground"
        />
      </span>
      {controls}
      {url && !controls ? (
        // The link stretches over the tile, so a thumb can tap anywhere to open.
        <a
          href={url}
          target="_blank"
          rel="noreferrer"
          aria-label={t('openApp', { name: app.name })}
          className="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg bg-primary px-3 text-sm font-medium text-primary-foreground after:absolute after:inset-0 after:rounded-xl"
        >
          {t('open')}
          <ExternalLinkGlassIcon className="size-4" aria-hidden="true" />
        </a>
      ) : null}
      {controls ? null : (
        <Link
          to="/apps/$name"
          params={{ name: app.name }}
          aria-label={t('manageApp', { name: app.name })}
          className="relative z-10 inline-flex size-10 shrink-0 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <SettingsGlassIcon className="size-5" aria-hidden="true" />
        </Link>
      )}
    </li>
  )
}

// ref: 75fd696ab5e7
