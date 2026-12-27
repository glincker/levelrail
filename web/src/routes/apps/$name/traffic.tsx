import { createFileRoute } from '@tanstack/react-router'
import { VisitorsSection } from '../../../components/trafficDetail/VisitorsSection'
import { TrafficDetailPanel } from '../../../components/trafficDetail/TrafficDetailPanel'
import { parseTrafficSearch } from '../../../lib/observabilitySearch'

// App-scoped RED traffic view (internal/api/traffic_app.go).
export const Route = createFileRoute('/apps/$name/traffic')({
  validateSearch: parseTrafficSearch,
  component: TrafficSection,
})

function TrafficSection() {
  const { name } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <div className="space-y-4">
      <VisitorsSection app={name} />
      <TrafficDetailPanel
        app={name}
        initialWindow={search.window}
        onWindowChange={(next) => {
          void navigate({
            search: next === '5m' ? {} : { window: next },
            replace: true,
          })
        }}
      />
    </div>
  )
}
