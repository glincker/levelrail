import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, LayoutTemplateGlassIcon } from '@thesvg/ui-react'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { useQuery } from '@tanstack/react-query'
import { staticSitesQueryOptions } from '../queries/staticSites'
import { LoadError } from './LoadError'
import { useDomainUrl } from './overview/useAppUrl'
import { SiteLinkActions } from './pages/SiteLinkActions'

// Read-only summary of build.type: static sites on the
// Apps list page. Static sites are a genuinely different resource kind
// from an app (no container, no store.DesiredService row: see
// internal/store/static_site.go), so they don't belong mixed into
// AppRow's list, but until now a static site deployed via git push had
// no dashboard visibility anywhere at all. Deliberately just a name +
// domains summary: no detail page, no creation flow, and no delete
// action, because none of those exist on the backend yet either
// (GET /api/v1/static-sites is the only route). Renders nothing when
// there are no static sites, so an operator who has never used
// build.type: static never sees an empty card cluttering the page they
// already land on for apps.
export function StaticSitesCard() {
  const { t } = useTranslation('common')
  // Not suspense: this card must never hold back the app list above it.
  const {
    data: sites = [],
    isError,
    error,
    refetch,
  } = useQuery(staticSitesQueryOptions())
  const toUrl = useDomainUrl(sites.length > 0)

  if (isError) {
    return (
      <LoadError
        title={t('pages.title', { defaultValue: 'Pages' })}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }

  if (sites.length === 0) {
    return null
  }

  return (
    <Card className="gap-0 py-0">
      <div className="flex items-center gap-2 border-b border-border px-4 py-2.5">
        <LayoutTemplateGlassIcon
          className="size-5 text-muted-foreground"
          aria-hidden="true"
        />
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          <Link
            to="/pages"
            className="underline-offset-2 hover:underline focus-visible:underline"
          >
            {t('pages.title', { defaultValue: 'Pages' })}
          </Link>
        </h2>
        <span className="text-xs text-muted-foreground">
          {t('pages.count', { count: sites.length })}
        </span>
      </div>
      <ul>
        {sites.map((site) => (
          <li
            key={site.name}
            className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-2.5 last:border-b-0"
          >
            <Link
              to="/pages/$name"
              params={{ name: site.name }}
              className="truncate text-sm font-medium text-foreground underline-offset-2 hover:underline focus-visible:underline"
            >
              {site.name}
            </Link>
            <span className="flex min-w-0 flex-wrap items-center justify-end gap-1.5">
              {site.domains.length > 0 ? (
                site.domains.map((domain) => (
                  <span
                    key={domain}
                    className="inline-flex items-center gap-0.5"
                  >
                    <Badge
                      variant="outline"
                      className="gap-1 font-mono text-xs text-muted-foreground"
                    >
                      <GlobeGlassIcon className="size-4.5" aria-hidden="true" />
                      {domain}
                    </Badge>
                    <SiteLinkActions url={toUrl(domain)} site={domain} />
                  </span>
                ))
              ) : (
                <span className="text-xs text-muted-foreground/60 italic">
                  {t('pages.noDomain', { defaultValue: 'no domain' })}
                </span>
              )}
            </span>
          </li>
        ))}
      </ul>
    </Card>
  )
}
