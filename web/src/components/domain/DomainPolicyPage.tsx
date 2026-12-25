import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { PageHeader } from '../shell/PageHeader'
import { useDomainPolicies } from '../../queries/domainPolicies'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import { EditStandaloneDialog } from '../domains/StandaloneRowParts'
import { DangerZoneTab } from './DangerZoneTab'
import { DomainAsCode } from './DomainAsCode'
import { ForwardingTab } from './ForwardingTab'
import { OverviewTab } from './OverviewTab'
import type { DomainFix } from './domainSearch'
import { DOMAIN_TABS, type DomainTab } from './domainTabs'

const AccessTab = lazy(() =>
  import('./AccessTab').then((m) => ({ default: m.AccessTab })),
)

const CacheTab = lazy(() =>
  import('./CacheTab').then((m) => ({ default: m.CacheTab })),
)

const HeadersTab = lazy(() =>
  import('./HeadersTab').then((m) => ({ default: m.HeadersTab })),
)

const PortsTab = lazy(() =>
  import('./PortsTab').then((m) => ({ default: m.PortsTab })),
)

const RedirectsTab = lazy(() =>
  import('./RedirectsTab').then((m) => ({ default: m.RedirectsTab })),
)

export function DomainPolicyPage({
  app,
  domain,
  tab,
  fix,
  onTab,
}: {
  app: string
  domain: string
  tab: DomainTab
  fix?: DomainFix
  onTab: (tab: DomainTab) => void
}) {
  const { t } = useTranslation('domainPolicies')
  const { data, error, isLoading, refetch } = useDomainPolicies(app, domain)
  const [editing, setEditing] = useState(false)
  const standalone = app === STANDALONE_SCOPE

  const header = (
    <>
      <PageHeader
        breadcrumb={
          <Link to="/domains" className="hover:underline">
            {t('page.breadcrumb')}
          </Link>
        }
        title={<span className="font-mono">{domain}</span>}
        description={
          standalone
            ? t('page.descriptionStandalone')
            : t('page.description', { app })
        }
        actions={
          <>
            <Link
              to="/firewall/rules"
              search={{ scope: domain }}
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('page.firewall')}
            </Link>
            {standalone ? (
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setEditing(true)
                }}
              >
                {t('page.editTarget')}
              </Button>
            ) : app ? (
              <DomainAsCode app={app} domain={domain} />
            ) : null}
          </>
        }
      />
      {standalone ? (
        <EditStandaloneDialog
          domain={domain}
          open={editing}
          onOpenChange={setEditing}
        />
      ) : null}
    </>
  )

  if (!app) {
    return (
      <div className="space-y-4">
        {header}
        <EmptyState
          icon={<CircleAlertGlassIcon className="size-6 text-tone-danger" />}
          title={t('page.missingAppTitle')}
          description={t('page.missingApp')}
          action={
            <Link
              to="/domains"
              className="text-sm text-primary hover:underline"
            >
              {t('page.backToDomains')}
            </Link>
          }
        />
      </div>
    )
  }
  if (isLoading) {
    return (
      <div className="space-y-4">
        {header}
        <Skeleton className="h-8 w-full max-w-xl" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }
  if (error || !data) {
    return (
      <div className="space-y-4">
        {header}
        <EmptyState
          icon={<CircleAlertGlassIcon className="size-6 text-tone-danger" />}
          title={t('page.loadFailed')}
          description={error?.message ?? ''}
          action={
            <Button
              type="button"
              variant="outline"
              onClick={() => void refetch()}
            >
              {t('page.retry')}
            </Button>
          }
        />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      {header}
      <Tabs value={tab} onValueChange={(v) => onTab(v as DomainTab)}>
        <TabsList variant="line" className="flex-wrap">
          {DOMAIN_TABS.map((k) => (
            <TabsTrigger key={k} value={k}>
              {t(`tabs.${k}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview" className="pt-2">
          <OverviewTab app={app} domain={domain} policies={data} fix={fix} />
        </TabsContent>
        <TabsContent value="redirects" className="pt-2">
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <RedirectsTab app={app} domain={domain} />
          </Suspense>
        </TabsContent>
        <TabsContent value="headers" className="pt-2">
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <HeadersTab app={app} domain={domain} policies={data} />
          </Suspense>
        </TabsContent>
        <TabsContent value="forwarding" className="pt-2">
          <ForwardingTab app={app} domain={domain} policies={data} />
        </TabsContent>
        <TabsContent value="access" className="pt-2">
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <AccessTab app={app} domain={domain} policies={data} />
          </Suspense>
        </TabsContent>
        <TabsContent value="cache" className="pt-2">
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <CacheTab app={app} domain={domain} policies={data} />
          </Suspense>
        </TabsContent>
        <TabsContent value="ports" className="pt-2">
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <PortsTab app={app} domain={domain} />
          </Suspense>
        </TabsContent>
        <TabsContent value="danger" className="pt-2">
          <DangerZoneTab app={app} domain={domain} policies={data} />
        </TabsContent>
      </Tabs>
    </div>
  )
}
