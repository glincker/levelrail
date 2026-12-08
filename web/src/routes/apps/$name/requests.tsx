import { createFileRoute } from '@tanstack/react-router'
import { EdgeAccessPanel } from '../../../components/edgeAccess/EdgeAccessPanel'
import { RequestInspectorCard } from '../../../components/apps/RequestInspectorCard'

// App-scoped edge access records (internal/api/access_log.go).
export const Route = createFileRoute('/apps/$name/requests')({
  component: RequestsSection,
})

function RequestsSection() {
  const { name } = Route.useParams()
  return (
    <div className="space-y-4">
      <RequestInspectorCard key={name} name={name} />
      <EdgeAccessPanel app={name} />
    </div>
  )
}
