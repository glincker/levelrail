import { lazy, Suspense } from 'react'
import { useDeployAttempts } from '../../../queries/deployAttempts'
import { MetricsDashboard } from '../../MetricsDashboard'
import { AppMetricsExport } from '../../metrics/AppMetricsExport'
import type { MetricsSearch } from '../../../lib/observabilitySearch'

// Lazy so the scraped metrics picker stays out of the first-load bundle.
const AppScrapedMetricsCard = lazy(() =>
  import('../../AppScrapedMetricsCard').then((m) => ({
    default: m.AppScrapedMetricsCard,
  })),
)

const ReplicaMetricsCard = lazy(() =>
  import('../../ReplicaMetricsCard').then((m) => ({
    default: m.ReplicaMetricsCard,
  })),
)

interface MetricsTabProps {
  name: string
  search: MetricsSearch
  onSearchChange: (next: MetricsSearch) => void
}

// Search state is owned by the caller: the URL on the classic route, local state in the sheet.
export function MetricsTab({ name, search, onSearchChange }: MetricsTabProps) {
  const { data: deployAttempts } = useDeployAttempts(name)
  return (
    <div className="@container space-y-4">
      <AppMetricsExport appName={name} search={search} />
      <MetricsDashboard
        appName={name}
        deployAttempts={deployAttempts}
        search={search}
        onSearchChange={onSearchChange}
      />
      <Suspense fallback={null}>
        <ReplicaMetricsCard appName={name} search={search} />
        <AppScrapedMetricsCard appName={name} />
      </Suspense>
    </div>
  )
}

// ref: 4159c23b0c0b
