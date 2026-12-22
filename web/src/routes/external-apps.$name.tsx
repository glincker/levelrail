import { createFileRoute } from '@tanstack/react-router'
import { ExternalAppPage } from '../components/externalApps/ExternalAppPage'

export const Route = createFileRoute('/external-apps/$name')({
  component: ExternalAppRoute,
})

function ExternalAppRoute() {
  const { name } = Route.useParams()
  return <ExternalAppPage name={name} />
}
