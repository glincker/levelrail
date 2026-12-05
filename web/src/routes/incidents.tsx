import { createFileRoute } from '@tanstack/react-router'
import { IncidentsPage } from '@/components/incidents/IncidentsPage'
import { parseIncidentSearch } from '@/components/incidents/incidentSearch'

export const Route = createFileRoute('/incidents')({
  validateSearch: parseIncidentSearch,
  component: IncidentsRoute,
})

function IncidentsRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <IncidentsPage
      search={search}
      onSearch={(next) => void navigate({ search: next, replace: !next.id })}
    />
  )
}

// ref: 9d968142f4e2
