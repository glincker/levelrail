import { lazy, Suspense } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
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
import type { DomainDetail } from '../../types/domainDetail'
import { DomainHeader } from './DomainHeader'
import { HealthStrip, NeedsAttention } from './HealthStrip'
import './domainDetail.css'

export type DetailTab = 'overview' | 'dns' | 'activity' | 'settings'

// Each tab is its own chunk, so a closed tab costs nothing on first paint.
const OverviewTab = lazy(() => import('./tabs/OverviewTab'))
const DnsTab = lazy(() => import('./tabs/DnsTab'))
const ActivityTab = lazy(() => import('./tabs/ActivityTab'))
const SettingsTab = lazy(() => import('./tabs/SettingsTab'))

function Quiet({ children }: Readonly<{ children: string }>) {
  return (
    <p role="status" className="py-8 text-center text-sm text-muted-foreground">
      {children}
    </p>
  )
}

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
  const { data, error, isPending } = useQuery(
    domainDetailQueryOptions(hostname),
  )

  if (error instanceof DomainNotFoundError && !error.pending) {
    return (
      <div className="space-y-2 py-8 text-center">
        <p className="text-sm font-medium">
          {t('notFound.title', { hostname })}
        </p>
        <Link to="/domains" className="text-sm text-muted-foreground underline">
          {t('notFound.back')}
        </Link>
      </div>
    )
  }
  if (error && !(error instanceof DomainNotFoundError)) {
    return <Quiet>{t('loadFailed')}</Quiet>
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
