import { createFileRoute } from '@tanstack/react-router'
import { ErrorsPanel } from '../../../components/errorTracking/ErrorsPanel'
import { parseErrorsSearch } from '../../../lib/errorsSearch'

// App-scoped errors: Sentry SDK events received for this app, grouped into
// issues (internal/api/errors_issues.go). Filters and the open issue live in
// the URL so a link reproduces the view.
export const Route = createFileRoute('/apps/$name/errors')({
  validateSearch: parseErrorsSearch,
  component: ErrorsSection,
})

function ErrorsSection() {
  const { name } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <ErrorsPanel
      app={name}
      search={search}
      onSearch={(next) => {
        void navigate({ search: next, replace: true })
      }}
    />
  )
}
