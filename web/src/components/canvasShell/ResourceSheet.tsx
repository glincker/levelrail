import { lazy, Suspense, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Skeleton } from '@/components/ui/skeleton'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useDatabase } from '../../queries/databases'
import type { ContextNode } from '../../lib/viewContext'
import type { LogsSearch, MetricsSearch } from '../../lib/observabilitySearch'
import {
  NODE_PARAM,
  SHEET_PARAM,
  classicPathFor,
  nodeFromSearch,
  parseSheetTab,
  sheetTabsFor,
  type SheetTab,
} from './resourceSheetTabs'

// Every body is its own chunk, so the canvas route does not grow.
const DeploysTab = lazy(() =>
  import('../apps/tabs/DeploysTab').then((m) => ({ default: m.DeploysTab })),
)
const OverviewTab = lazy(() =>
  import('../apps/tabs/OverviewTab').then((m) => ({ default: m.OverviewTab })),
)
const DomainsTab = lazy(() =>
  import('../apps/tabs/DomainsTab').then((m) => ({ default: m.DomainsTab })),
)
const LogsTab = lazy(() =>
  import('../apps/tabs/LogsTab').then((m) => ({ default: m.LogsTab })),
)
const EnvironmentTab = lazy(() =>
  import('../apps/tabs/EnvironmentTab').then((m) => ({
    default: m.EnvironmentTab,
  })),
)
const ExecTab = lazy(() =>
  import('../apps/tabs/ExecTab').then((m) => ({ default: m.ExecTab })),
)
const MetricsTab = lazy(() =>
  import('../apps/tabs/MetricsTab').then((m) => ({ default: m.MetricsTab })),
)
const SettingsTab = lazy(() =>
  import('../canvas/inspector/InspectorSettingsTab').then((m) => ({
    default: m.InspectorSettingsTab,
  })),
)
const ExtensionsPanel = lazy(() =>
  import('../databaseExtensions/DatabaseExtensionsPanel').then((m) => ({
    default: m.DatabaseExtensionsPanel,
  })),
)
const DbDataTab = lazy(() =>
  import('../databases/tabs/DataTab').then((m) => ({ default: m.DataTab })),
)
const DbCredentialsTab = lazy(() =>
  import('../databases/tabs/CredentialsTab').then((m) => ({
    default: m.CredentialsTab,
  })),
)
const DbBackupsTab = lazy(() =>
  import('../databases/tabs/BackupsTab').then((m) => ({
    default: m.BackupsTab,
  })),
)
const DbMetricsTab = lazy(() =>
  import('../databases/tabs/MetricsTab').then((m) => ({
    default: m.MetricsTab,
  })),
)
const DbSettingsTab = lazy(() =>
  import('../databases/tabs/SettingsTab').then((m) => ({
    default: m.SettingsTab,
  })),
)

interface SheetProps {
  tab: string | undefined
  onTab: (tab: SheetTab) => void
  onClose: () => void
}

function ClassicLink({ node, tab }: { node: ContextNode; tab: SheetTab }) {
  const t = useUntypedNamespaceT('canvas')
  const path = classicPathFor(node, tab)
  if (!path) return null
  return (
    <div className="flex flex-col items-start gap-2 rounded-lg border border-border bg-card p-4">
      <p className="text-sm text-muted-foreground">
        {t(`sheet.reason.${node.kind}.${tab}`)}
      </p>
      <Link
        to={path}
        className="rounded-md text-sm font-medium text-primary underline-offset-4 outline-hidden hover:underline focus-visible:ring-2 focus-visible:ring-ring"
      >
        {t('sheet.openClassic')}
      </Link>
    </div>
  )
}

function AppBody({ name, tab }: { name: string; tab: SheetTab }) {
  const [logsSearch, setLogsSearch] = useState<LogsSearch>({})
  const [metricsSearch, setMetricsSearch] = useState<MetricsSearch>({})
  if (tab === 'deployments') {
    return (
      <div className="flex flex-col gap-6">
        <LogsTab
          name={name}
          search={logsSearch}
          onSearchChange={setLogsSearch}
        />
        <DeploysTab name={name} />
      </div>
    )
  }
  if (tab === 'overview') return <OverviewTab name={name} />
  if (tab === 'domains') return <DomainsTab name={name} />
  if (tab === 'variables') return <EnvironmentTab name={name} />
  if (tab === 'metrics') {
    return (
      <MetricsTab
        name={name}
        search={metricsSearch}
        onSearchChange={setMetricsSearch}
      />
    )
  }
  if (tab === 'console') return <ExecTab name={name} />
  if (tab === 'settings') return <SettingsTab appName={name} />
  return <ClassicLink node={{ kind: 'app', name }} tab={tab} />
}

function SheetFrame({
  node,
  tabs,
  active,
  onTab,
  onClose,
  children,
}: {
  node: ContextNode
  tabs: SheetTab[]
  active: SheetTab
  onTab: (tab: SheetTab) => void
  onClose: () => void
  children: React.ReactNode
}) {
  const t = useUntypedNamespaceT('canvas')
  return (
    <Sheet
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <SheetContent
        side="right"
        sizeKey="canvas-resource-sheet"
        className="sm:w-[60vw] sm:max-w-[60vw]"
      >
        <SheetHeader>
          <SheetTitle className="truncate">{node.name}</SheetTitle>
        </SheetHeader>
        <div className="flex min-h-0 flex-1 flex-col gap-4 px-4 pb-4">
          <Tabs
            value={active}
            onValueChange={(next) => {
              const hit = tabs.find((x) => x === next)
              if (hit) onTab(hit)
            }}
          >
            <TabsList aria-label={t('sheet.tabsLabel')} className="max-w-full">
              {tabs.map((id) => (
                <TabsTrigger key={id} value={id}>
                  {t(`sheet.tab.${id}`)}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <div className="min-h-0 flex-1 overflow-y-auto">
            <Suspense
              fallback={<Skeleton className="h-40 w-full" aria-hidden="true" />}
            >
              {children}
            </Suspense>
          </div>
        </div>
      </SheetContent>
    </Sheet>
  )
}

function DatabaseSheet({
  node,
  tab,
  onTab,
  onClose,
}: SheetProps & { node: ContextNode }) {
  const { data: database } = useDatabase(node.name)
  const active = parseSheetTab(node, tab, database.engine)
  return (
    <SheetFrame
      node={node}
      tabs={sheetTabsFor(node, database.engine)}
      active={active}
      onTab={onTab}
      onClose={onClose}
    >
      {active === 'extensions' ? (
        <ExtensionsPanel database={node.name} engine={database.engine} />
      ) : active === 'data' ? (
        <DbDataTab name={node.name} />
      ) : active === 'credentials' ? (
        <DbCredentialsTab name={node.name} />
      ) : active === 'backups' ? (
        <DbBackupsTab name={node.name} />
      ) : active === 'metrics' ? (
        <DbMetricsTab name={node.name} />
      ) : active === 'settings' ? (
        <DbSettingsTab name={node.name} />
      ) : (
        <ClassicLink node={node} tab={active} />
      )}
    </SheetFrame>
  )
}

export function ResourceSheet({
  node,
  ...rest
}: SheetProps & { node: ContextNode }) {
  if (node.kind === 'database') return <DatabaseSheet node={node} {...rest} />
  const active = parseSheetTab(node, rest.tab)
  return (
    <SheetFrame
      node={node}
      tabs={sheetTabsFor(node)}
      active={active}
      onTab={rest.onTab}
      onClose={rest.onClose}
    >
      <AppBody name={node.name} tab={active} />
    </SheetFrame>
  )
}

// Reads ?node and ?sheet so a refresh or a shared link reopens the same sheet.
export function ResourceSheetHost() {
  const search: Record<string, unknown> = useSearch({ strict: false })
  const navigate = useNavigate()
  const node = nodeFromSearch(search[NODE_PARAM])
  if (!node) return null
  const sheet =
    typeof search[SHEET_PARAM] === 'string' ? search[SHEET_PARAM] : undefined
  return (
    <ResourceSheet
      node={node}
      tab={sheet}
      onTab={(next) => {
        void navigate({
          to: '.',
          search: (prev: Record<string, unknown>) => ({
            ...prev,
            [SHEET_PARAM]: next,
          }),
          replace: true,
        })
      }}
      onClose={() => {
        void navigate({
          to: '.',
          search: (prev: Record<string, unknown>) => ({
            ...prev,
            [NODE_PARAM]: undefined,
            [SHEET_PARAM]: undefined,
          }),
        })
      }}
    />
  )
}

// ref: 67ddffdf2ede
