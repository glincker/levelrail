import { createFileRoute } from '@tanstack/react-router'
import { SecretRequestView } from '../components/secretShare/SecretRequestView'

// Public: someone was asked for a secret. Opening the page does not use the link; sending does.
export const Route = createFileRoute('/secret-request/$token')({
  component: SecretRequestPage,
})

function SecretRequestPage() {
  const { token } = Route.useParams()
  return <SecretRequestView token={token} />
}

// ref: b8b32af4dad9
