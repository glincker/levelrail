import { Suspense, lazy, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { useDashboardTabs } from '@/hooks/useDashboardTabs'
import {
  METRICS_TAB,
  START_TAB,
  boardTab,
  metricsDoc,
  savedDashboardId,
  savedTabId,
} from '@/lib/dashboardTabs'
import { useDashboards } from '@/queries/customDashboards'
import { useSetupGuide } from '@/queries/setupGuide'
import { DashboardTabBar } from './DashboardTabBar'
import { ImportBoardDialog } from './ImportBoardDialog'
import { NewDashboardDialog } from './NewDashboardDialog'
import { RenameBoardDialog } from './RenameBoardDialog'
import { useBoardActions } from './useBoardActions'

const MIN_APPS_FOR_BOARDS = 2
const FULL_PERCENT = 100

// Non-Start tabs stay out of the home route chunk until selected.
const DashboardView = lazy(() =>
  import('@/components/dashboards/DashboardView').then((m) => ({
    default: m.DashboardView,
  })),
)
const MetricsView = lazy(() =>
  import('./MetricsView').then((m) => ({ default: m.MetricsView })),
)
const DashboardPresent = lazy(() =>
  import('@/components/dashboards/DashboardPresent').then((m) => ({
    default: m.DashboardPresent,
  })),
)
// Renders nothing until there is a suggestion, so it stays off the route chunk.
const PackSuggestion = lazy(() =>
  import('./PackSuggestion').then((m) => ({ default: m.PackSuggestion })),
)

/** Tab bar plus the active view: Start (passed in), the built-in Metrics, or a saved board. Only the shown tab mounts, so hidden boards fetch nothing. */
export function DashboardViews({
  start,
  hasApps,
  appCount = 0,
  board,
  onTabChange,
}: {
  start: ReactNode
  hasApps: boolean
  /** Total apps; fewer than two keeps Start as the landing tab. */
  appCount?: number
  /** From ?board=: a saved board id, or "start" / "metrics". */
  board?: string
  /** Reports a tab picked here so the route can put it in the URL. */
  onTabChange?: (next: string, previous: string) => void
}) {
  const { t } = useTranslation('dashboard')
  const list = useDashboards()
  const rows = list.data ?? []
  const guide = useSetupGuide()
  const onboarding =
    hasApps &&
    ((appCount > 0 && appCount < MIN_APPS_FOR_BOARDS) ||
      (guide.data !== undefined && guide.data.ready_percent < FULL_PERCENT))
  const tabs = useDashboardTabs(
    rows.map((d) => d.id),
    hasApps,
    onboarding,
  )
  // A page without Start content (Canvas) drops that tab and lands on Metrics.
  const noStart = start === null
  const selected =
    noStart && tabs.selected === START_TAB ? METRICS_TAB : tabs.selected
  const shown = noStart
    ? tabs.shown.filter((id) => id !== START_TAB)
    : tabs.shown
  const hidden = noStart
    ? tabs.hidden.filter((id) => id !== START_TAB)
    : tabs.hidden
  const [starterOpen, setStarterOpen] = useState(false)
  const [renaming, setRenaming] = useState(false)
  const [importing, setImporting] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [editing, setEditing] = useState(false)
  const { select } = tabs
  const pick = (id: string) => {
    select(id)
    onTabChange?.(id, selected)
  }
  const actions = useBoardActions((id) => {
    pick(savedTabId(id))
  })

  useEffect(() => {
    if (board) select(boardTab(board))
  }, [board, select])

  const labelOf = (id: string) => {
    if (id === START_TAB) return t('tabs.start')
    if (id === METRICS_TAB) return t('tabs.metrics')
    return rows.find((d) => d.id === savedDashboardId(id))?.name ?? id
  }

  // Saved tabs and the apps-based default stay unresolved until the list
  // arrives; avoid flashing the wrong tab.
  const waiting =
    (list.isLoading &&
      (savedDashboardId(tabs.storedTab) !== null ||
        (!tabs.hasStored && hasApps))) ||
    // The guide can only move the choice to Start, so Start never waits for it.
    (hasApps &&
      appCount >= MIN_APPS_FOR_BOARDS &&
      selected !== START_TAB &&
      guide.isLoading)
  const current = rows.find((d) => d.id === savedDashboardId(selected))
  const presentable = shown.flatMap((id) => {
    if (id === METRICS_TAB) {
      return hasApps
        ? [{ id, name: labelOf(id), doc: metricsDoc(labelOf(id)) }]
        : []
    }
    const row = rows.find((d) => d.id === savedDashboardId(id))
    return row ? [{ id, name: row.name, doc: row.doc }] : []
  })

  let body: ReactNode = start
  // Only the panel waits: the tab bar above is already live.
  if (waiting) body = <Skeleton aria-busy="true" className="h-64 w-full" />
  else if (selected === METRICS_TAB) {
    body = (
      <MetricsView
        busy={actions.busy}
        hasApps={hasApps}
        onStart={() => {
          pick(START_TAB)
        }}
        onCustomize={() => {
          setStarterOpen(true)
        }}
      />
    )
  } else if (current) {
    body = (
      <DashboardView
        key={current.id + current.updated_at}
        current={current}
        editing={editing}
        onEditingChange={setEditing}
      />
    )
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <DashboardTabBar
          shown={shown}
          hidden={hidden}
          selected={selected}
          labelOf={labelOf}
          onSelect={(id) => {
            setEditing(false)
            pick(id)
          }}
          onHide={(id) => {
            tabs.hide(id)
            if (id === selected) onTabChange?.(START_TAB, selected)
          }}
          onShow={tabs.show}
          onMove={tabs.move}
          onAdd={() => {
            setStarterOpen(true)
          }}
          boardActions={
            current
              ? {
                  editable: current.editable,
                  editing,
                  busy: actions.busy,
                  onEdit: () => {
                    setEditing((e) => !e)
                  },
                  onRename: () => {
                    setRenaming(true)
                  },
                  onExport: (format) => {
                    actions.exportBoard(current, format)
                  },
                  onDelete: () => {
                    setDeleting(true)
                  },
                }
              : null
          }
        />
        <Suspense fallback={null}>
          <DashboardPresent boards={presentable} />
        </Suspense>
      </div>
      <Suspense fallback={null}>
        <PackSuggestion
          busy={actions.busy}
          onAdd={(doc) => actions.create(doc)}
        />
      </Suspense>
      {/* Keyed so each tab settles in rather than snapping into place. */}
      <div
        key={selected}
        className="motion-safe:animate-in motion-safe:fade-in-0 motion-safe:slide-in-from-bottom-2 motion-safe:duration-300 motion-safe:ease-out"
        role="tabpanel"
        id="dashboard-tabpanel"
        aria-labelledby={`dashboard-tab-${selected}`}
      >
        <Suspense fallback={<Skeleton className="h-64 w-full" />}>
          {body}
        </Suspense>
      </div>
      <NewDashboardDialog
        open={starterOpen}
        busy={actions.busy}
        emptyName={t('tabs.emptyName')}
        copyDoc={
          selected === METRICS_TAB ? metricsDoc(t('tabs.metrics')) : undefined
        }
        onOpenChange={setStarterOpen}
        onImport={() => {
          setStarterOpen(false)
          setImporting(true)
        }}
        onCreate={(doc) => {
          actions.create(doc, () => {
            setStarterOpen(false)
          })
        }}
      />
      {importing ? (
        <ImportBoardDialog
          busy={actions.busy}
          onOpenChange={setImporting}
          onImport={(text) => {
            actions.importText(text, () => {
              setImporting(false)
            })
          }}
          onImportUrl={(url) => {
            actions.importUrl(url, () => {
              setImporting(false)
            })
          }}
        />
      ) : null}
      {renaming && current ? (
        <RenameBoardDialog
          name={current.name}
          busy={actions.renaming}
          onOpenChange={setRenaming}
          onSave={(name) => {
            actions.rename(current, name, () => {
              setRenaming(false)
            })
          }}
        />
      ) : null}
      {current ? (
        <ConfirmDialog
          open={deleting}
          onOpenChange={setDeleting}
          title={t('manage.deleteTitle', { name: current.name })}
          description={t('manage.deleteBody')}
          confirmLabel={t('manage.delete')}
          tone="destructive"
          pending={actions.deleting}
          onConfirm={() => {
            actions.delete(current, () => {
              setDeleting(false)
            })
          }}
        />
      ) : null}
    </div>
  )
}
