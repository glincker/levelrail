import { lazy, Suspense, useRef, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { Tabs } from '@/components/ui/tabs'
import { Skeleton } from '@/components/ui/skeleton'
import { HealthTimeline } from './HealthTimeline'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useDatabase } from '../../queries/databases'
import { formatNode, type ContextNode } from '../../lib/viewContext'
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
import { useNodeListOptional } from '../../queries/nodes'
import { ServerSheetBody } from './ServerSheetBody'
import { SheetTabBar } from './SheetTabBar'
import { ResourceDock, type DockEntry } from './ResourceDock'
import { MAX_PINNED_SHEETS } from './sheetDock'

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

// Pinned sheets share one dock as a strip; the host owns which are pinned.
export interface SheetStack {
  entries: DockEntry[]
  pinned: boolean
  canPin: boolean
  onPick: (key: string) => void
  onTogglePin: () => void
  onCloseEntry?: (key: string) => void
}

interface SheetProps {
  tab: string | undefined
  onTab: (tab: SheetTab) => void
  onClose: () => void
  stack?: SheetStack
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
  if (tab === 'overview') {
    return (
      <div className="flex flex-col gap-4">
        <HealthTimeline name={name} />
        <OverviewTab name={name} />
      </div>
    )
  }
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
  stack,
  title,
  children,
}: {
  title?: string
  node: ContextNode
  tabs: SheetTab[]
  active: SheetTab
  onTab: (tab: SheetTab) => void
  onClose: () => void
  stack?: SheetStack
  children: React.ReactNode
}) {
  const key = formatNode(node)
  return (
    <ResourceDock
      title={title ?? node.name}
      entries={stack?.entries ?? [{ key, label: title ?? node.name }]}
      activeKey={key}
      onPick={stack?.onPick ?? (() => undefined)}
      pinned={stack?.pinned ?? false}
      canPin={stack?.canPin ?? false}
      onTogglePin={stack?.onTogglePin ?? (() => undefined)}
      onClose={onClose}
      onCloseEntry={stack?.onCloseEntry}
    >
      <Tabs
        value={active}
        onValueChange={(next) => {
          const hit = tabs.find((x) => x === next)
          if (hit) onTab(hit)
        }}
      >
        <SheetTabBar tabs={tabs} active={active} onTab={onTab} />
      </Tabs>
      <div className="@container min-h-0 flex-1 overflow-x-hidden overflow-y-auto">
        <Suspense
          fallback={<Skeleton className="h-40 w-full" aria-hidden="true" />}
        >
          {children}
        </Suspense>
      </div>
    </ResourceDock>
  )
}

function DatabaseSheet({
  node,
  tab,
  onTab,
  onClose,
  stack,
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
      stack={stack}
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

function ServerSheet({
  node,
  tab,
  onTab,
  onClose,
  stack,
}: SheetProps & { node: ContextNode }) {
  const active = parseSheetTab(node, tab)
  const { data: nodes } = useNodeListOptional()
  const title = nodes?.find((n) => n.id === node.name)?.name
  return (
    <SheetFrame
      node={node}
      tabs={sheetTabsFor(node)}
      active={active}
      onTab={onTab}
      onClose={onClose}
      stack={stack}
      title={title}
    >
      <ServerSheetBody id={node.name} tab={active} />
    </SheetFrame>
  )
}

export function ResourceSheet({
  node,
  ...rest
}: SheetProps & { node: ContextNode }) {
  if (node.kind === 'database') return <DatabaseSheet node={node} {...rest} />
  if (node.kind === 'server') return <ServerSheet node={node} {...rest} />
  const active = parseSheetTab(node, rest.tab)
  return (
    <SheetFrame
      node={node}
      tabs={sheetTabsFor(node)}
      active={active}
      onTab={rest.onTab}
      onClose={rest.onClose}
      stack={rest.stack}
    >
      <AppBody name={node.name} tab={active} />
    </SheetFrame>
  )
}

// Reads ?node and ?sheet so a refresh or a shared link reopens the same sheet.
// Pinned nodes stay in the dock strip while another one is opened (max MAX_PINNED_SHEETS).
export function ResourceSheetHost() {
  const search: Record<string, unknown> = useSearch({ strict: false })
  const navigate = useNavigate()
  const node = nodeFromSearch(search[NODE_PARAM])
  const [pins, setPins] = useState<ContextNode[]>([])
  // Last tab per node, so switching between pinned sheets keeps each place.
  const tabs = useRef(new Map<string, SheetTab>())
  const { data: serverNodes } = useNodeListOptional()
  if (!node) return null
  const key = formatNode(node)
  const sheet =
    typeof search[SHEET_PARAM] === 'string' ? search[SHEET_PARAM] : undefined

  const go = (next: ContextNode | undefined, replace = false) => {
    if (sheet) tabs.current.set(key, sheet as SheetTab)
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) => ({
        ...prev,
        [NODE_PARAM]: next ? formatNode(next) : undefined,
        [SHEET_PARAM]: next
          ? (tabs.current.get(formatNode(next)) ?? sheetTabsFor(next)[0])
          : undefined,
      }),
      replace,
    })
  }
  const isPinned = pins.some((p) => formatNode(p) === key)
  const rest = pins.filter((p) => formatNode(p) !== key)
  const stack: SheetStack = {
    entries: [...pins, ...(isPinned ? [] : [node])].map((n) => ({
      key: formatNode(n),
      label:
        n.kind === 'server'
          ? (serverNodes?.find((x) => x.id === n.name)?.name ?? n.name)
          : n.name,
    })),
    pinned: isPinned,
    canPin: pins.length < MAX_PINNED_SHEETS,
    onPick: (k) => {
      const hit = [...pins, node].find((n) => formatNode(n) === k)
      if (hit) go(hit)
    },
    onTogglePin: () => setPins(isPinned ? rest : [...pins, node]),
    onCloseEntry: (k) => {
      if (k === key) {
        setPins(rest)
        go(rest.at(-1))
      } else setPins(pins.filter((p) => formatNode(p) !== k))
    },
  }
  return (
    <ResourceSheet
      node={node}
      tab={sheet}
      stack={stack}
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
        setPins(rest)
        // Closing a pinned sheet falls back to the next one in the dock.
        go(rest.at(-1))
      }}
    />
  )
}

// ref: 67ddffdf2ede
