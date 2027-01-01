import { lazy, Suspense } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, Navigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  healthItems,
  overallState,
  present,
} from '../../lib/domainDetailChecks'
import {
  DomainNotFoundError,
  domainDetailQueryOptions,
} from '../../queries/domainDetail'
import { useStandaloneDomains } from '../../queries/standaloneDomains'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import type { DomainDetail } from '../../types/domainDetail'
import { DomainHeader } from './DomainHeader'
import { HealthStrip, NeedsAttention } from './HealthStrip'
import { LoadError } from '../LoadError'
import './domainDetail.css'

export type DetailTab = 'overview' | 'dns' | 'activity' | 'settings'

// Each tab is its own chunk, so a closed tab costs nothing on first paint.
const OverviewTab = lazy(() => import('./tabs/OverviewTab'))
const DnsTab = lazy(() => import('./tabs/DnsTab'))
const ActivityTab = lazy(() => import('./tabs/ActivityTab'))
const SettingsTab = lazy(() => import('./tabs/SettingsTab'))

function Pending({ label }: Readonly<{ label: string }>) {
  return (
    <div role="status" className="dd-page" aria-busy="true">
      <span className="sr-only">{label}</span>
      <Skeleton className="h-8 w-72" />
      <Skeleton className="h-20 w-full" />
      <Skeleton className="h-48 w-full" />
    </div>
  )
}

function TabBody({ tab, d }: Readonly<{ tab: DetailTab; d: DomainDetail }>) {
  return (
    <Suspense fallback={<Skeleton className="h-48 w-full" />}>
      {tab === 'overview' ? <OverviewTab d={d} /> : null}
      {tab === 'dns' ? <DnsTab d={d} /> : null}
      {tab === 'activity' ? <ActivityTab d={d} /> : null}
      {tab === 'settings' ? <SettingsTab d={d} /> : null}
    </Suspense>
  )
}

// The aggregated read knows apps and zones only, so a direct route 404s here.
function Missing({
  hostname,
  final,
  onRetry,
}: Readonly<{ hostname: string; final: boolean; onRetry?: () => void }>) {
  const { t } = useTranslation(['domainDetail', 'common'])
  const routes = useStandaloneDomains()
  const host = hostname.toLowerCase()
  if (routes.data?.some((r) => r.domain.toLowerCase() === host)) {
    return (
      <Navigate
        to="/domains/$domain"
        params={{ domain: hostname }}
        search={{ app: STANDALONE_SCOPE }}
        replace
      />
    )
  }
  if (!final) return <Pending label={t('loading')} />
  return (
    <div className="space-y-2 py-8 text-center">
      <p className="text-sm font-medium">{t('notFound.title', { hostname })}</p>
      {onRetry ? (
        <Button variant="outline" size="sm" onClick={onRetry}>
          {t('common:actions.retry')}
        </Button>
      ) : null}
      <div>
        <Link to="/domains" className="text-sm text-muted-foreground underline">
          {t('notFound.back')}
        </Link>
      </div>
    </div>
  )
}

export default function DomainDetailPage({
  hostname,
  tab,
  onTab,
}: Readonly<{
  hostname: string
  tab?: DetailTab
  onTab?: (tab: DetailTab) => void
}>) {
  const { t } = useTranslation('domainDetail')
  const { data, error, failureReason, isPending, refetch } = useQuery(
    domainDetailQueryOptions(hostname),
  )

  // A pending 404 that outlived its retries is final too, never a spinner.
  const notFound =
    error instanceof DomainNotFoundError && (!error.pending || !data)
  const retrying = !data && failureReason instanceof DomainNotFoundError
  if (notFound || retrying) {
    const pending = error instanceof DomainNotFoundError && error.pending
    return (
      <Missing
        hostname={hostname}
        final={notFound}
        onRetry={pending ? () => void refetch() : undefined}
      />
    )
  }
  if (error && !(error instanceof DomainNotFoundError)) {
    return (
      <LoadError
        title={t('loadFailed')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (isPending || !data) return <Pending label={t('loading')} />

  const items = healthItems(data)
  const tabs: DetailTab[] = present(data.dns)
    ? ['overview', 'dns', 'activity', 'settings']
    : ['overview', 'activity', 'settings']
  const active = tab && tabs.includes(tab) ? tab : 'overview'
  return (
    <div className="dd-page">
      <DomainHeader d={data} overall={overallState(items)} />
      <HealthStrip items={items} />
      <NeedsAttention items={items} detail={data} />
      <Tabs
        value={active}
        onValueChange={(v) => {
          const next = tabs.find((id) => id === v)
          if (next) onTab?.(next)
        }}
        className="dd-page"
      >
        <TabsList variant="line" aria-label={t('tabs.label')}>
          {tabs.map((id) => (
            <TabsTrigger key={id} value={id}>
              {t(`tabs.${id}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        {tabs.map((id) => (
          <TabsContent key={id} value={id}>
            {id === active ? <TabBody tab={id} d={data} /> : null}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  )
}

// ref: ebc97b9239e7
