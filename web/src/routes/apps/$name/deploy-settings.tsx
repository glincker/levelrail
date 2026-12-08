import { createFileRoute } from '@tanstack/react-router'
import { useApp } from '../../../queries/apps'
import { pickStringSearch } from '../../../lib/urlDialog'
import { DeploySettingsIndex } from '../../../components/deploySettings/DeploySettingsIndex'

// The one home for deploy settings, grouped by when they act: Build, Run,
// Safety, Automation. Each row opens its card in a side sheet (?panel=).
export const Route = createFileRoute('/apps/$name/deploy-settings')({
  validateSearch: (search: Record<string, unknown>): { panel?: string } =>
    pickStringSearch(search, ['panel']),
  component: DeploySettingsSection,
})

function DeploySettingsSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)
  return <DeploySettingsIndex key={name} app={app} />
}
