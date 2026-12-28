import { lazy, Suspense } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { usePageTitle } from '../hooks/usePageTitle'
import {
  deployLogsPath,
  deploymentsInfiniteOptions,
  deploymentsLaneOptions,
  deploymentsSummaryOptions,
} from '../queries/deployments'
import { DeploymentsSectionTabs } from '../components/shell/SectionTabGroups'
import { DeploymentsPage } from '../components/deployments/DeploymentsPage'
import { DeploymentsViewSwitch } from '../components/deployments/DeploymentsViewSwitch'
import { PageTemplate } from '../components/shell/PageTemplate'
import { CommitFinder } from '../components/deployments/CommitFinder'
import { DeliveryMetricsCard } from '../components/deployments/DeliveryMetricsCard'
import {
  DEFAULT_DELIVERY_WINDOW,
  parseDeliveryWindow,
  type DeliveryWindow,
} from '../queries/deliveryMetrics'
import {
  parseDeploymentsSearch,
  toUrlSearch,
  type UrlSearch,
  windowOf,
} from '../lib/deploymentFilters'

const PreviewsOverview = lazy(() =>
  import('../components/deployments/PreviewsOverview').then((m) => ({
    default: m.PreviewsOverview,
  })),
)

// Cross-app deploy list. Filters and the open drawer live in the URL so a view can be shared.
export const Route = createFileRoute('/deployments')({
  validateSearch: (
    search: Record<string, unknown>,
  ): UrlSearch & { dw?: DeliveryWindow; view?: 'previews' } => {
    const { d, ...filters } = parseDeploymentsSearch(search)
    const dw = parseDeliveryWindow(search.dw)
    return {
      ...toUrlSearch(filters, d),
      ...(search.view === 'previews' ? { view: 'previews' as const } : {}),
      ...(dw === DEFAULT_DELIVERY_WINDOW ? {} : { dw }),
    }
  },
  // Starts the three sibling reads before the page chunk runs; the page reuses the same keys.
  loader: ({ context: { queryClient }, location }) => {
    const s = parseDeploymentsSearch(location.search)
    void queryClient.prefetchInfiniteQuery(
      deploymentsInfiniteOptions({
        status: s.status,
        trigger: s.trigger,
        app: s.app,
        environment: s.environment,
        branch: s.branch,
        author: s.author,
        q: s.q,
        ...windowOf(s),
      }),
    )
    void queryClient.prefetchQuery(deploymentsLaneOptions())
    void queryClient.prefetchQuery(deploymentsSummaryOptions())
  },
  component: DeploymentsRoute,
})

function DeploymentsRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const goTo = useNavigate()
  const { t } = useTranslation('deploys')
  usePageTitle(t('page.title'))
  if (search.view === 'previews') {
    return (
      <PageTemplate title={t('page.title')} width="wide">
        <DeploymentsSectionTabs />
        <DeploymentsViewSwitch previews />
        <Suspense fallback={null}>
          <PreviewsOverview />
        </Suspense>
      </PageTemplate>
    )
  }
  return (
    <DeploymentsPage
      tabs={
        <>
          <DeploymentsSectionTabs />
          <CommitFinder />
        </>
      }
      viewSwitch={<DeploymentsViewSwitch previews={false} />}
      metrics={
        <DeliveryMetricsCard
          window={search.dw ?? DEFAULT_DELIVERY_WINDOW}
          onWindowChange={(dw) => {
            void navigate({ search: { ...search, dw }, replace: true })
          }}
        />
      }
      search={parseDeploymentsSearch(search)}
      onViewApproval={() => {
        void goTo({ to: '/approvals' })
      }}
      onOpenDetails={(d) => {
        void goTo(deployLogsPath(d))
      }}
      onSearchChange={(next) => {
        void navigate({ search: { ...next, dw: search.dw }, replace: true })
      }}
    />
  )
}
