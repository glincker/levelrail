import { useState } from 'react'
import { MetricsDashboard } from '../../MetricsDashboard'
import { useDeployAttempts } from '../../../queries/deployAttempts'
import type { MetricsSearch } from '../../../lib/observabilitySearch'

// Range and compare stay local to the panel, so the canvas URL does not churn.
export function InspectorMetricsTab({ appName }: { appName: string }) {
  const { data: attempts } = useDeployAttempts(appName)
  const [search, setSearch] = useState<MetricsSearch>({})
  return (
    <div className="@container">
      <MetricsDashboard
        appName={appName}
        deployAttempts={attempts}
        search={search}
        onSearchChange={setSearch}
      />
    </div>
  )
}

// ref: 2353da732ccd
