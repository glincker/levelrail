import { createFileRoute } from '@tanstack/react-router'
import { SecretShareView } from '../components/secretShare/SecretShareView'

// Public: the recipient of a one-time link. Looking never consumes; only the button does.
export const Route = createFileRoute('/s/$token')({
  component: SecretSharePage,
})

function SecretSharePage() {
  const { token } = Route.useParams()
  return <SecretShareView token={token} />
}

// ref: 0a1cde7fcc2e
