import { createFileRoute } from '@tanstack/react-router'
import { CredentialsTab } from '../../../components/databases/tabs/CredentialsTab'

export const Route = createFileRoute('/databases/$name/credentials')({
  component: CredentialsSection,
})

function CredentialsSection() {
  const { name } = Route.useParams()
  return <CredentialsTab name={name} />
}
