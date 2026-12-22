import { lazy, Suspense, useState } from 'react'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Skeleton } from '@/components/ui/skeleton'
import { useUntypedNamespaceT } from '../../../i18n/untypedNamespaceT'
import {
  INSPECTOR_TABS,
  isInspectorTab,
  type InspectorTab,
} from './inspectorTabs'
import type { LogsSearch } from '../../../lib/observabilitySearch'

// Each body is its own chunk so the canvas route does not grow.
const OverviewTab = lazy(() =>
  import('../../apps/tabs/OverviewTab').then((m) => ({
    default: m.OverviewTab,
  })),
)
const DeploysTab = lazy(() =>
  import('../../apps/tabs/DeploysTab').then((m) => ({ default: m.DeploysTab })),
)
const LogsTab = lazy(() =>
  import('../../apps/tabs/LogsTab').then((m) => ({ default: m.LogsTab })),
)
const EnvironmentTab = lazy(() =>
  import('../../apps/tabs/EnvironmentTab').then((m) => ({
    default: m.EnvironmentTab,
  })),
)
const MetricsTab = lazy(() =>
  import('./InspectorMetricsTab').then((m) => ({
    default: m.InspectorMetricsTab,
  })),
)
const SettingsTab = lazy(() =>
  import('./InspectorSettingsTab').then((m) => ({
    default: m.InspectorSettingsTab,
  })),
)
const DomainsTab = lazy(() =>
  import('../../apps/tabs/DomainsTab').then((m) => ({ default: m.DomainsTab })),
)

interface StripProps {
  tab: InspectorTab | null
  onTabChange: (tab: InspectorTab | null) => void
}

// Empty value means the node summary, so the strip always has a selection.
export function NodeInspectorStrip({ tab, onTabChange }: StripProps) {
  const t = useUntypedNamespaceT('canvasInspector')
  return (
    <Tabs
      value={tab ?? 'summary'}
      onValueChange={(next) => {
        onTabChange(
          isInspectorTab(String(next)) ? (next as InspectorTab) : null,
        )
      }}
    >
      {/* Wraps instead of scrolling, so no tab is ever clipped. */}
      <TabsList
        aria-label={t('label')}
        className="w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto"
      >
        <TabsTrigger value="summary" className="h-7 flex-none">
          {t('summary')}
        </TabsTrigger>
        {INSPECTOR_TABS.map((id) => (
          <TabsTrigger key={id} value={id} className="h-7 flex-none">
            {t(`tab.${id}`)}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  )
}

interface BodyProps {
  appName: string
  tab: InspectorTab
}

export function NodeInspectorBody({ appName, tab }: BodyProps) {
  const [logsSearch, setLogsSearch] = useState<LogsSearch>({})
  return (
    <Suspense
      fallback={<Skeleton className="h-40 w-full" aria-hidden="true" />}
    >
      {tab === 'overview' ? <OverviewTab name={appName} /> : null}
      {tab === 'deploys' ? <DeploysTab name={appName} /> : null}
      {tab === 'logs' ? (
        <LogsTab
          name={appName}
          search={logsSearch}
          onSearchChange={(next) => {
            setLogsSearch(next)
          }}
        />
      ) : null}
      {tab === 'environment' ? <EnvironmentTab name={appName} /> : null}
      {tab === 'metrics' ? <MetricsTab appName={appName} /> : null}
      {tab === 'deploy-settings' ? <SettingsTab appName={appName} /> : null}
      {tab === 'domains' ? <DomainsTab name={appName} /> : null}
    </Suspense>
  )
}

// ref: 1796aaf21972
