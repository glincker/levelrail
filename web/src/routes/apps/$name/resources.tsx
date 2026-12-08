import { createFileRoute } from '@tanstack/react-router'
import { useApp } from '../../../queries/apps'
import { useIsStaticSite } from '../../../queries/staticSites'
import { ResourcesSummary } from '../../../components/apps/ResourcesSummary'
import { StaticResources } from '../../../components/apps/StaticResources'
import { ResourceLimitsEditor } from '../../../components/ResourceLimitsEditor'
import { OptimisePanel } from '../../../components/resourceAdvisor/OptimisePanel'
import { LabelsEditor } from '../../../components/LabelsEditor'
import { SleepPointerRow } from '../../../components/sleep/SleepPointerRow'
import { AppAutoscaleCard } from '../../../components/AppAutoscaleCard'
import { AppBudgetCard } from '../../../components/AppBudgetCard'
import { AppScalePanel } from '../../../components/AppScalePanel'
import { AppReplicaTable } from '../../../components/AppReplicaTable'
import { AppNextCacheRow } from '../../../components/AppNextCacheRow'

// Also home to the autoscale and budget cards, moved off the
// deploys page since they govern capacity and cost, not deploys.
// Former "resources" tab, now a real deep-linkable route. Reads app data
// from the query cache the parent layout route's loader already primed.
export const Route = createFileRoute('/apps/$name/resources')({
  component: ResourcesSection,
})

function ResourcesSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)
  const isStatic = useIsStaticSite(name)

  // No container means nothing to size, scale or cap: show disk and traffic.
  if (isStatic) return <StaticResources name={name} />

  return (
    <div className="space-y-6">
      <ResourcesSummary app={app} />
      <AppScalePanel app={app} />
      <AppReplicaTable appName={name} />
      <OptimisePanel appName={name} />
      <ResourceLimitsEditor app={app} />
      <AppAutoscaleCard appName={name} />
      <SleepPointerRow appName={name} />
      <AppBudgetCard appName={name} />
      <AppNextCacheRow app={app} />
      <LabelsEditor app={app} />
    </div>
  )
}
