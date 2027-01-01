import { Suspense, lazy } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { pollMs } from '../lib/pollTier'
import { useQuery } from '@tanstack/react-query'
import {
  appPanelQueryOptions,
  appSampleQueryOptions,
  appsSummaryQueryOptions,
} from '../queries/appPages'
import { appsMetricsQueryOptions } from '../queries/appsMetrics'
import { nodeListQueryOptions } from '../queries/nodes'
import { backupReadinessQueryOptions } from '../queries/backupReadiness'
import { controlPlaneDrQueryOptions } from '../queries/controlPlaneDr'
import { resilienceReportQueryOptions } from '../queries/resilience'
import { setupGuideQueryOptions } from '../queries/setupGuide'
import { userListQueryOptions } from '../queries/users'
import { useEnvironmentScope } from '../lib/environmentScope'
import { DashboardHome } from '../components/dashboard/DashboardHome'
import { FollowedAppsCard } from '../components/dashboard/FollowedAppsCard'
import { PlatformReceiptCard } from '../components/dashboard/PlatformReceiptCard'
import { DashboardSiteDrop } from '../components/dashboard/DashboardSiteDrop'
import { StaleDataNotice } from '../components/dashboard/StaleDataNotice'
import { useShellMode } from '../hooks/useViewMode'
import { METRICS_TAB, START_TAB, savedDashboardId } from '../lib/dashboardTabs'
import { PanelHost } from '../components/plugins/PanelHost'
import { DashboardPending } from '@/components/dashboard/DashboardPending'
import { HOME_APPS_SHOWN } from '../components/dashboard/AppsPanel'

const ProjectWall = lazy(() => import('../components/projectWall/ProjectWall'))

// The loader only starts the fetches: both are full-fleet scans on the server,
// and awaiting them held the whole page on a skeleton. Sections render as data lands.
interface HomeSearch {
  board?: string
  tab?: 'start' | 'metrics'
}

export const Route = createFileRoute('/')({
  validateSearch: (search: Record<string, unknown>): HomeSearch => {
    if (search.tab === 'start' || search.tab === 'metrics')
      return { tab: search.tab }
    return typeof search.board === 'string' && search.board
      ? { board: search.board }
      : {}
  },
  loader: ({ context: { queryClient } }) => {
    void queryClient.prefetchQuery(appsSummaryQueryOptions())
    void queryClient.prefetchQuery(appSampleQueryOptions())
    void queryClient.prefetchQuery(userListQueryOptions())
    // Cards below the hero read these on mount: start them with the page, never await.
    void queryClient.prefetchQuery(appPanelQueryOptions(HOME_APPS_SHOWN))
    void queryClient.prefetchQuery(appsMetricsQueryOptions())
    void queryClient.prefetchQuery(nodeListQueryOptions())
    void queryClient.prefetchQuery(backupReadinessQueryOptions())
    void queryClient.prefetchQuery(controlPlaneDrQueryOptions())
    void queryClient.prefetchQuery(resilienceReportQueryOptions())
    void queryClient.prefetchQuery(setupGuideQueryOptions())
  },
  component: DashboardPage,
  pendingComponent: DashboardPending,
})

function tabSearch(id: string): HomeSearch {
  if (id === START_TAB || id === METRICS_TAB) return { tab: id }
  return { board: savedDashboardId(id) ?? id }
}

function DashboardPage() {
  useEnvironmentScope()
  const summaryQuery = useQuery({
    ...appsSummaryQueryOptions(),
    // Crashes and health never publish, so these keep the normal pace.
    refetchInterval: pollMs('active'),
    refetchOnWindowFocus: false,
  })
  const sampleQuery = useQuery({
    ...appSampleQueryOptions(),
    refetchInterval: pollMs('active'),
    refetchOnWindowFocus: false,
  })
  const summary = summaryQuery.data
  const sample = sampleQuery.data
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const board = search.tab ?? search.board
  // A bare "/" is first stamped with the tab on screen, so Back returns to it.
  const onTabChange = async (next: string, previous: string) => {
    if (next === previous) return
    if (!board) await navigate({ search: tabSearch(previous), replace: true })
    await navigate({ search: tabSearch(next) })
  }
  const { mode } = useShellMode()
  if (mode === 'canvas')
    return (
      <Suspense fallback={null}>
        <ProjectWall />
      </Suspense>
    )
  return (
    <div className="space-y-6">
      <StaleDataNotice queries={[summaryQuery, sampleQuery]} />
      <DashboardHome
        summary={summary}
        sample={sample}
        board={board}
        onTabChange={(next, previous) => void onTabChange(next, previous)}
      />
      <FollowedAppsCard />
      <PlatformReceiptCard />
      <DashboardSiteDrop />
      <PanelHost slot="dashboard" />
    </div>
  )
}
