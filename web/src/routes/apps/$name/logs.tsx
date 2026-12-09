import { lazy, Suspense, useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArchiveGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  BugGlassIcon,
  SearchGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { useDeployStatus } from '../../../queries/deploys'
import { deployAttemptsQueryOptions } from '../../../queries/deployAttempts'
import { logsTabState } from '../../../lib/appTabState'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { useAppHelpers } from '../../../queries/appHelpers'
import { HelperLogsPanel } from '../../../components/apps/HelperLogsPanel'
import { LogSearchPanel } from '../../../components/LogSearchPanel'
import { LiveLogViewer } from '../../../components/LiveLogViewer'
import { LogArchivePanel } from '../../../components/LogArchivePanel'
import { LogSignaturesPanel } from '../../../components/LogSignaturesPanel'
import {
  CreateLogAlertDialog,
  type LogAlertDefaults,
} from '../../../components/CreateLogAlertDialog'
import { AppLogBudgetField } from '../../../components/logBudgets/AppLogBudgetField'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { parseLogsSearch, type LogsTab } from '../../../lib/observabilitySearch'
import { LogsServiceSelect } from '../../../components/LogsServiceSelect'
import { SavedLogQueriesMenu } from '../../../components/SavedLogQueriesMenu'
import { rangeSeconds, signatureToRegex } from '../../../lib/logExplorer'
import type { LogQuerySpec } from '../../../types/logExplorer'

const AccessLogSearchPanel = lazy(
  () => import('../../../components/accessLog/AccessLogSearchPanel'),
)

// App-scoped logs section: a live-tailing terminal plus stored search, error
// signatures and the archive. Search filters and the time window live in the
// URL (`tab`, `q`, `level`, `container`, `stream`, `field`, `signature`,
// `from`, `to`) so a link from a metrics spike or a copied permalink
// reproduces the exact view.
export const Route = createFileRoute('/apps/$name/logs')({
  validateSearch: parseLogsSearch,
  // Not awaited: starts beside the layout loader instead of after the first render.
  loader: ({ context: { queryClient }, params: { name } }) => {
    void queryClient.prefetchQuery(deployAttemptsQueryOptions(name))
  },
  component: LogsSection,
})

function LogsSkeleton() {
  return (
    <div className="flex h-full flex-col gap-3" aria-hidden="true">
      <Skeleton className="h-9 w-96 max-w-full" />
      <div className="flex flex-wrap items-center gap-2">
        <Skeleton className="h-9 w-48" />
        <Skeleton className="h-9 w-40" />
      </div>
      <Skeleton className="min-h-64 flex-1" />
    </div>
  )
}

function LogsSection() {
  const { name } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const { t } = useTranslation('observability')
  // Same cache key the Overview route primes: lets an empty live tail say
  // why (the app's current reconcile condition).
  const { data: conditions } = useDeployStatus(name)
  // Shares the deploy-attempts cache with the Deployments tab, so no extra fetch.
  const attempts = useQuery(deployAttemptsQueryOptions(name))
  const tab: LogsTab = search.tab ?? (search.from ? 'search' : 'live')
  const [alertDefaults, setAlertDefaults] = useState<LogAlertDefaults | null>(
    null,
  )

  const { t: tc } = useTranslation('appContainers')
  const helpers = useAppHelpers(name).data?.helpers ?? []

  const openSavedQuery = (spec: LogQuerySpec) => {
    const secs = rangeSeconds(spec.range)
    const to = spec.to ?? (secs > 0 ? new Date().toISOString() : undefined)
    const from =
      spec.from ??
      (secs > 0 ? new Date(Date.now() - secs * 1000).toISOString() : undefined)
    void navigate({
      search: {
        tab: 'search',
        q: spec.q,
        level: spec.level,
        stream: spec.stream,
        container: spec.container,
        field: spec.fields?.length ? spec.fields : undefined,
        from: from && to ? from : undefined,
        to: from && to ? to : undefined,
      },
      replace: true,
    })
  }

  const state = logsTabState({
    loading: attempts.isLoading,
    attemptCount: attempts.data?.length ?? 0,
    conditionCount: conditions.length,
  })
  if (state === 'loading') return <LogsSkeleton />
  if (state === 'empty') {
    return (
      <EmptyState
        kind="first-run"
        icon={<TerminalGlassIcon className="size-5" aria-hidden="true" />}
        title={t('liveLogs.neverDeployedTitle')}
        description={t('liveLogs.neverDeployedBody')}
        action={
          <Button
            size="sm"
            render={<Link to="/apps/$name/deploys" params={{ name }} />}
            nativeButton={false}
          >
            {t('liveLogs.neverDeployedAction')}
          </Button>
        }
      />
    )
  }

  return (
    <Tabs
      value={tab}
      onValueChange={(next) => {
        void navigate({
          search: (prev) => ({ ...prev, tab: next as LogsTab }),
          replace: true,
        })
      }}
      className="flex h-full flex-col gap-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <TabsList className="w-fit">
          <TabsTrigger value="live" className="gap-1.5">
            <TerminalGlassIcon className="size-5" aria-hidden="true" />
            Live
          </TabsTrigger>
          <TabsTrigger value="search" className="gap-1.5">
            <SearchGlassIcon className="size-5" aria-hidden="true" />
            Search
          </TabsTrigger>
          <TabsTrigger value="errors" className="gap-1.5">
            <BugGlassIcon className="size-5" aria-hidden="true" />
            {t('explorer.tabErrors')}
          </TabsTrigger>
          <TabsTrigger value="archive" className="gap-1.5">
            <ArchiveGlassIcon className="size-5" aria-hidden="true" />
            Archive
          </TabsTrigger>
          <TabsTrigger value="requests" className="gap-1.5">
            <GlobeGlassIcon className="size-5" aria-hidden="true" />
            {t('accessSearch.tab')}
          </TabsTrigger>
          {helpers.length > 0 ? (
            <TabsTrigger value="helpers" className="gap-1.5">
              <LayersGlassIcon className="size-5" aria-hidden="true" />
              {tc('helpers.title')}
            </TabsTrigger>
          ) : null}
        </TabsList>
        {tab !== 'search' ? (
          <SavedLogQueriesMenu
            appName={name}
            current={{}}
            currentSpec={{}}
            onApply={openSavedQuery}
          />
        ) : null}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <LogsServiceSelect name={name} />
        <AppLogBudgetField app={name} />
      </div>

      <TabsContent value="live" className="flex-1">
        <LiveLogViewer appName={name} conditions={conditions} />
      </TabsContent>
      <TabsContent value="search" className="flex-1">
        <LogSearchPanel
          appName={name}
          search={search}
          onSearchChange={(next) => {
            void navigate({
              search: { ...next, tab: 'search' },
              replace: true,
            })
          }}
        />
      </TabsContent>
      <TabsContent value="errors" className="flex-1">
        <LogSignaturesPanel
          appName={name}
          onViewLines={(sig, range) => {
            void navigate({
              search: {
                tab: 'search',
                signature: sig.id,
                level: sig.level || undefined,
                from: range.from.toISOString(),
                to: range.to.toISOString(),
              },
              replace: true,
            })
          }}
          onAlert={(sig) => {
            setAlertDefaults({
              name: t('explorer.alertDefaultName', { app: name }),
              regex: signatureToRegex(sig.template),
              level: sig.level || 'error',
            })
          }}
        />
      </TabsContent>
      <TabsContent value="archive" className="flex-1 overflow-y-auto">
        <LogArchivePanel appName={name} />
      </TabsContent>
      <TabsContent value="requests" className="flex-1 overflow-y-auto">
        {tab === 'requests' ? (
          <Suspense fallback={null}>
            <AccessLogSearchPanel appName={name} />
          </Suspense>
        ) : null}
      </TabsContent>
      <TabsContent value="helpers" className="flex-1">
        {tab === 'helpers' ? (
          <HelperLogsPanel
            appName={name}
            helpers={helpers}
            selected={search.helper}
            onSelect={(helper) => {
              void navigate({
                search: { tab: 'helpers', helper },
                replace: true,
              })
            }}
          />
        ) : null}
      </TabsContent>
      {alertDefaults ? (
        <CreateLogAlertDialog
          appName={name}
          open
          onOpenChange={(open) => {
            if (!open) {
              setAlertDefaults(null)
            }
          }}
          defaults={alertDefaults}
        />
      ) : null}
    </Tabs>
  )
}
