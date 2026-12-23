import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { ProviderHubPage } from '../../components/providerHub/ProviderHubPage'
import {
  parseHubAction,
  type HubAction,
} from '../../components/providerHub/hubActionRules'

export const Route = createFileRoute('/hubs/provider/$providerId')({
  validateSearch: (search: Record<string, unknown>): { action?: HubAction } => {
    const action = parseHubAction(search.action)
    return action ? { action } : {}
  },
  component: ProviderHubRoute,
})

function ProviderHubRoute() {
  const { providerId } = Route.useParams()
  const { action } = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  return (
    <ProviderHubPage
      providerId={providerId}
      action={action}
      onActionHandled={() =>
        void navigate({ search: { action: undefined }, replace: true })
      }
    />
  )
}

// ref: 9c7a3bd15453
