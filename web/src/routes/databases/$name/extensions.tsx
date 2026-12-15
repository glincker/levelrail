import { createFileRoute } from '@tanstack/react-router'
import { DatabaseExtensionsPanel } from '../../../components/databaseExtensions/DatabaseExtensionsPanel'
import { useDatabase } from '../../../queries/databases'

export const Route = createFileRoute('/databases/$name/extensions')({
  component: ExtensionsSection,
})

function ExtensionsSection() {
  const { name } = Route.useParams()
  const { data: database } = useDatabase(name)
  return <DatabaseExtensionsPanel database={name} engine={database.engine} />
}

// ref: 5a108e20527b
