import { createFileRoute } from '@tanstack/react-router'
import { DataTab } from '../../../components/databases/tabs/DataTab'

export const Route = createFileRoute('/databases/$name/explorer')({
  component: ExplorerSection,
})

function ExplorerSection() {
  const { name } = Route.useParams()
  return <DataTab name={name} />
}
