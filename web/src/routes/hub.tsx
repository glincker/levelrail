import { createFileRoute } from '@tanstack/react-router'
import { HubPage } from '../components/hub/HubPage'
import { parseHubSearch, type HubSearch } from '../lib/hubSearch'

export const Route = createFileRoute('/hub')({
  validateSearch: (search: Record<string, unknown>): HubSearch =>
    parseHubSearch(search),
  component: HubRoute,
})

function HubRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <HubPage
      search={search}
      onSearchChange={(next) => {
        void navigate({ search: next, replace: true })
      }}
    />
  )
}
