import { createFileRoute } from '@tanstack/react-router'
import { EnvironmentTab } from '../../../components/apps/tabs/EnvironmentTab'

// Reads app data from the query cache the parent layout route's loader primed.
export const Route = createFileRoute('/apps/$name/environment')({
  component: EnvironmentSection,
})

function EnvironmentSection() {
  const { name } = Route.useParams()
  return <EnvironmentTab name={name} />
}
