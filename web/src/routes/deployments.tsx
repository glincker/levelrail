import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { deployLogsPath } from '../queries/deployments'
import { DeploymentsSectionTabs } from '../components/shell/SectionTabGroups'
import { DeploymentsPage } from '../components/deployments/DeploymentsPage'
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
} from '../lib/deploymentFilters'

// Cross-app deploy list. Filters and the open drawer live in the URL so a view can be shared.
export const Route = createFileRoute('/deployments')({
  validateSearch: (
    search: Record<string, unknown>,
  ): UrlSearch & { dw?: DeliveryWindow } => {
    const { d, ...filters } = parseDeploymentsSearch(search)
    const dw = parseDeliveryWindow(search.dw)
    return {
      ...toUrlSearch(filters, d),
      ...(dw === DEFAULT_DELIVERY_WINDOW ? {} : { dw }),
    }
  },
  component: DeploymentsRoute,
})

function DeploymentsRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const goTo = useNavigate()
  return (
    <DeploymentsPage
      tabs={
        <>
          <DeploymentsSectionTabs />
          <DeliveryMetricsCard
            window={search.dw ?? DEFAULT_DELIVERY_WINDOW}
            onWindowChange={(dw) => {
              void navigate({ search: { ...search, dw }, replace: true })
            }}
          />
        </>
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
