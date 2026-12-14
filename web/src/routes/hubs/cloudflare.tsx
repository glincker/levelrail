import { createFileRoute } from '@tanstack/react-router'
import { CloudflareHubPage } from '../../components/cloudflareHub/CloudflareHubPage'

export const Route = createFileRoute('/hubs/cloudflare')({
  validateSearch: (search: Record<string, unknown>): { tab?: string } =>
    typeof search.tab === 'string' && search.tab ? { tab: search.tab } : {},
  component: CloudflareHubRoute,
})

function CloudflareHubRoute() {
  const { tab } = Route.useSearch()
  return <CloudflareHubPage initialTab={tab} />
}

// ref: bf307cc3a346
