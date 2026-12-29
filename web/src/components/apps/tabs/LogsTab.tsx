import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArchiveGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  BugGlassIcon,
  FileGlassIcon,
  SearchGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { useDeployStatus } from '../../../queries/deploys'
import { deployAttemptsQueryOptions } from '../../../queries/deployAttempts'
import { logsTabState } from '../../../lib/appTabState'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { LoadError } from '../../LoadError'
import { Skeleton } from '@/components/ui/skeleton'
import { useAppHelpers } from '../../../queries/appHelpers'
import { HelperLogsPanel } from '../../apps/HelperLogsPanel'
import { LiveLogViewer } from '../../LiveLogViewer'
import type { LogAlertDefaults } from '../../CreateLogAlertDialog'
import { AppLogBudgetField } from '../../logBudgets/AppLogBudgetField'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import type { LogsSearch, LogsTab } from '../../../lib/observabilitySearch'
import { LogsServiceSelect } from '../../LogsServiceSelect'
import { SavedLogQueriesMenu } from '../../SavedLogQueriesMenu'
import { rangeSeconds, signatureToRegex } from '../../../lib/logExplorer'
import type { LogQuerySpec } from '../../../types/logExplorer'

const AccessLogSearchPanel = lazy(
  () => import('../../accessLog/AccessLogSearchPanel'),
)

const AppLogFiles = lazy(() => import('../../logsearch/AppLogFiles'))

// Only the live tail is on screen by default, so the other panels load on demand.
const LogSearchPanel = lazy(() =>
  import('../../LogSearchPanel').then((m) => ({ default: m.LogSearchPanel })),
)
const LogArchivePanel = lazy(() =>
  import('../../LogArchivePanel').then((m) => ({ default: m.LogArchivePanel })),
)
const LogSignaturesPanel = lazy(() =>
  import('../../LogSignaturesPanel').then((m) => ({
    default: m.LogSignaturesPanel,
  })),
)
const NewPatterns = lazy(() =>
  import('../../logsearch/NewPatterns').then((m) => ({
    default: m.NewPatterns,
  })),
)
const CreateLogAlertDialog = lazy(() =>
  import('../../CreateLogAlertDialog').then((m) => ({
    default: m.CreateLogAlertDialog,
  })),
)

function PanelSkeleton() {
  return <Skeleton className="h-64 w-full" />
}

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

export interface LogsTabProps {
  name: string
  search: LogsSearch
  onSearchChange: (next: (prev: LogsSearch) => LogsSearch) => void
}

export function LogsTab({ name, search, onSearchChange }: LogsTabProps) {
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
    onSearchChange(() => ({
      tab: 'search',
      q: spec.q,
      level: spec.level,
      stream: spec.stream,
      container: spec.container,
      field: spec.fields?.length ? spec.fields : undefined,
      from: from && to ? from : undefined,
      to: from && to ? to : undefined,
    }))
  }

  const state = logsTabState({
    loading: attempts.isLoading,
    attemptCount: attempts.data?.length ?? 0,
    conditionCount: conditions.length,
  })
  if (state === 'loading') return <LogsSkeleton />
  // A failed history read is not "never deployed".
  if (state === 'empty' && attempts.isError && !attempts.data) {
    return (
      <LoadError
        error={attempts.error}
        onRetry={() => void attempts.refetch()}
      />
    )
  }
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
        onSearchChange((prev) => ({ ...prev, tab: next as LogsTab }))
      }}
      className="flex h-full flex-col gap-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <TabsList className="w-fit max-w-full flex-wrap group-data-horizontal/tabs:h-auto justify-start [&>*]:shrink-0">
          <TabsTrigger value="live" className="gap-1.5">
            <TerminalGlassIcon className="size-5" aria-hidden="true" />
            {t('explorer.tabLive')}
          </TabsTrigger>
          <TabsTrigger value="search" className="gap-1.5">
            <SearchGlassIcon className="size-5" aria-hidden="true" />
            {t('explorer.tabSearch')}
          </TabsTrigger>
          <TabsTrigger value="errors" className="gap-1.5">
            <BugGlassIcon className="size-5" aria-hidden="true" />
            {t('explorer.tabErrors')}
          </TabsTrigger>
          <TabsTrigger value="archive" className="gap-1.5">
            <ArchiveGlassIcon className="size-5" aria-hidden="true" />
            {t('explorer.tabArchive')}
          </TabsTrigger>
          <TabsTrigger value="requests" className="gap-1.5">
            <GlobeGlassIcon className="size-5" aria-hidden="true" />
            {t('accessSearch.tab')}
          </TabsTrigger>
          <TabsTrigger value="files" className="gap-1.5">
            <FileGlassIcon className="size-5" aria-hidden="true" />
            {t('logFiles.tab')}
          </TabsTrigger>
          {helpers.length > 0 ? (
            <TabsTrigger value="helpers" className="gap-1.5">
              <LayersGlassIcon className="size-5" aria-hidden="true" />
              {tc('helpers.title')}
            </TabsTrigger>
          ) : null}
        </TabsList>
        <div className="flex flex-wrap items-center gap-2">
          <LogsServiceSelect name={name} />
          {tab !== 'search' ? (
            <SavedLogQueriesMenu
              appName={name}
              current={{}}
              currentSpec={{}}
              onApply={openSavedQuery}
            />
          ) : null}
          <AppLogBudgetField app={name} />
        </div>
      </div>

      <TabsContent value="live" className="flex-1">
        <LiveLogViewer appName={name} conditions={conditions} />
      </TabsContent>
      <TabsContent value="search" className="flex-1">
        <Suspense fallback={<PanelSkeleton />}>
          <LogSearchPanel
            appName={name}
            search={search}
            onSearchChange={(next) => {
              onSearchChange(() => ({ ...next, tab: 'search' }))
            }}
          />
        </Suspense>
      </TabsContent>
      <TabsContent value="errors" className="flex-1">
        <Suspense fallback={<PanelSkeleton />}>
          <NewPatterns appName={name} />
          <LogSignaturesPanel
            appName={name}
            onViewLines={(sig, range) => {
              onSearchChange(() => ({
                tab: 'search',
                signature: sig.id,
                level: sig.level || undefined,
                from: range.from.toISOString(),
                to: range.to.toISOString(),
              }))
            }}
            onAlert={(sig) => {
              setAlertDefaults({
                name: t('explorer.alertDefaultName', { app: name }),
                regex: signatureToRegex(sig.template),
                level: sig.level || 'error',
              })
            }}
          />
        </Suspense>
      </TabsContent>
      <TabsContent value="archive" className="flex-1 overflow-y-auto">
        <Suspense fallback={<PanelSkeleton />}>
          <LogArchivePanel appName={name} />
        </Suspense>
      </TabsContent>
      <TabsContent value="requests" className="flex-1 overflow-y-auto">
        {tab === 'requests' ? (
          <Suspense fallback={<PanelSkeleton />}>
            <AccessLogSearchPanel
              appName={name}
              initial={{
                status: search.reqStatus,
                method: search.reqMethod,
                path: search.reqPath,
                q: search.reqQ,
                since: search.reqSince,
              }}
              onFiltersChange={(f) => {
                onSearchChange((prev) => ({
                  ...prev,
                  tab: 'requests',
                  reqStatus: f.status || undefined,
                  reqMethod: f.method || undefined,
                  reqPath: f.path || undefined,
                  reqQ: f.q || undefined,
                  reqSince: f.since || undefined,
                }))
              }}
            />
          </Suspense>
        ) : null}
      </TabsContent>
      <TabsContent value="files" className="flex-1 overflow-y-auto">
        {tab === 'files' ? (
          <Suspense fallback={<PanelSkeleton />}>
            <AppLogFiles appName={name} />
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
              onSearchChange(() => ({ tab: 'helpers', helper }))
            }}
          />
        ) : null}
      </TabsContent>
      {alertDefaults ? (
        <Suspense fallback={null}>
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
        </Suspense>
      ) : null}
    </Tabs>
  )
}

// ref: 90d2ca1fc9b8
