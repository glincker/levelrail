import { createFileRoute } from '@tanstack/react-router'
import { TracesPanel } from '../../../components/traces/TracesPanel'
import { parseTracesSearch } from '../../../lib/tracesSearch'

// App-scoped traces: OTLP spans received for this app, a list with filters
// and a waterfall per trace (internal/api/traces.go). Filters and the open
// trace live in the URL so a link reproduces the view.
export const Route = createFileRoute('/apps/$name/traces')({
  validateSearch: parseTracesSearch,
  component: TracesSection,
})

function TracesSection() {
  const { name } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <TracesPanel
      app={name}
      search={search}
      onSearch={(next) => {
        void navigate({ search: next, replace: true })
      }}
    />
  )
}
