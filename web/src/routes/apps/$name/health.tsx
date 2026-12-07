import { createFileRoute } from '@tanstack/react-router'
import { useApp } from '../../../queries/apps'
import { useIsStaticSite } from '../../../queries/staticSites'
import { HealthPage } from '../../../components/health/HealthPage'
import { pickStringSearch } from '../../../lib/urlDialog'
import { StaticHealth } from '../../../components/apps/StaticHealth'

// Former "health" tab, now a real deep-linkable route. Reads app data
// from the query cache the parent layout route's loader already primed.
export const Route = createFileRoute('/apps/$name/health')({
  validateSearch: (search: Record<string, unknown>): { panel?: string } =>
    pickStringSearch(search, ['panel']),
  component: HealthSection,
})

function HealthSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)

  const isStatic = useIsStaticSite(name)

  if (isStatic) return <StaticHealth name={name} />

  return <HealthPage key={name} app={app} />
}
