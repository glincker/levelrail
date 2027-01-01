import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { CARD_SURFACE } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { PLATFORM_ANCHORS } from '../../lib/platformSettingsIndex'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { domainUrl } from '../overview/useAppUrl'

/** Where the app's URL comes from: the apps base domain or a domain of its own. */
export function AppUrlSource({ domains }: Readonly<{ domains?: string[] }>) {
  const { t } = useTranslation('domainDetail')
  const settings = useQuery({ ...ingressSettingsQueryOptions(), retry: false })
  const host = domains?.[0]
  if (!host || !settings.data) return null
  const base = settings.data.apps_base_domain ?? ''
  const fromBase = base !== '' && host.endsWith(`.${base}`)

  return (
    <section
      aria-label={t('urlSource.label')}
      className={cn(CARD_SURFACE, 'flex flex-wrap items-center gap-2 p-3')}
    >
      <GlobeGlassIcon className="size-4 shrink-0" aria-hidden="true" />
      <a
        href={domainUrl(host, settings.data)}
        target="_blank"
        rel="noreferrer"
        className="min-w-0 font-mono text-sm break-all hover:underline"
      >
        {host}
      </a>
      <Badge variant={fromBase ? 'accent' : 'muted'}>
        {fromBase ? t('urlSource.base', { base }) : t('urlSource.own')}
      </Badge>
      <span className="ml-auto flex flex-wrap items-center gap-x-2 text-sm">
        <span className="text-muted-foreground">{t('urlSource.keep')}</span>
        <Link
          to="/settings/platform/addresses"
          hash={PLATFORM_ANCHORS.appsBaseDomain}
          className="font-medium underline"
        >
          {t('urlSource.change')}
        </Link>
      </span>
    </section>
  )
}

// ref: f8ef31f0d2c6
