import { createFileRoute } from '@tanstack/react-router'
import { deployAttemptsQueryOptions } from '../../../queries/deployAttempts'
import { parseLogsSearch } from '../../../lib/observabilitySearch'
import { LogsTab } from '../../../components/apps/tabs/LogsTab'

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

function LogsSection() {
  const { name } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <LogsTab
      name={name}
      search={search}
      onSearchChange={(next) => {
        void navigate({ search: next, replace: true })
      }}
    />
  )
}
