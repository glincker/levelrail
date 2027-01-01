import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  PackageGlassIcon,
  PlayGlassIcon,
  SettingsGlassIcon,
} from '@thesvg/ui-react'
import { logoIdForImage } from '../../lib/imageLogo'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useRunExternalApp, type ExternalApp } from '../../queries/externalApps'
import type { StandaloneDomain } from '../../queries/standaloneDomains'
import { ExternalStatus } from '../externalApps/ExternalAppControls'
import { externalUrl } from '../externalApps/externalTargets'
import { TemplateLogo } from '../TemplateLogo'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { useDomainUrl } from '../overview/useAppUrl'

function StartButton({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('liftExternal')
  const isRoot = useIsRoot()
  const run = useRunExternalApp(name)
  if (!isRoot) return null
  return (
    <button
      type="button"
      aria-label={t('startApp', { name })}
      disabled={run.isPending}
      onClick={() => {
        run.mutate('start')
      }}
      // Above the tile-wide open link.
      className="relative z-10 inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-border px-3 text-sm font-medium hover:bg-muted disabled:opacity-50"
    >
      <PlayGlassIcon className="size-4" aria-hidden="true" />
      {t('start')}
    </button>
  )
}

export function ExternalLaunchTile({
  app,
  domains,
  hidden = false,
  controls,
}: Readonly<{
  app: ExternalApp
  domains: StandaloneDomain[]
  hidden?: boolean
  controls?: ReactNode
}>) {
  const { t } = useTranslation('launch')
  const toUrl = useDomainUrl(domains.length > 0)
  const url = externalUrl(app, domains, window.location.hostname, toUrl)
  const address = url?.replace(/^https?:\/\//, '')
  return (
    <li
      className={cn(
        'relative flex min-w-0 items-center gap-3 rounded-xl border border-border bg-card p-3 transition-colors hover:bg-muted/50 motion-reduce:transition-none',
        hidden && 'border-dashed bg-transparent',
      )}
    >
      <span className="flex size-12 shrink-0 items-center justify-center rounded-xl bg-muted text-muted-foreground">
        <TemplateLogo
          id={logoIdForImage(app.containers?.[0]?.image ?? '') ?? ''}
          className="size-7"
          fallback={<PackageGlassIcon className="size-7" aria-hidden="true" />}
        />
      </span>
      <span className="flex min-w-0 flex-1 flex-col items-start gap-0.5">
        <TruncatedText
          as="span"
          text={app.name}
          className="text-sm font-medium text-foreground"
        />
        <ExternalStatus status={app.status} />
        <TruncatedText
          as="span"
          text={address ?? t('noAddress')}
          className="text-xs text-muted-foreground"
        />
      </span>
      {controls}
      {!controls && (app.status === 'stopped' || app.status === 'partial') ? (
        <StartButton name={app.name} />
      ) : null}
      {url && !controls ? (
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
          to="/external-apps/$name"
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
