import { ExportCsvButton } from '../export/ExportCsvButton'
import { deploymentRows } from '../../lib/exportRows'
import { PageTemplate } from '../shell/PageTemplate'
import { PageBanner } from '../PageBanner'
import { LazyDeploymentsDiagram } from '../banners/LazyDiagrams'
import {
  lazy,
  Suspense,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { getProjectScope } from '../../lib/projectScope'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import {
  ArrowUpGlassIcon,
  CircleAlertGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { StatusPill } from '@/components/kit'
import { EmptyState } from '@/components/ui/empty-state'
import { useNowTick } from '../../hooks/useNowTick'
import { useDeploymentActions } from '../../hooks/useDeploymentActions'
import { useDeploymentsKeyboard } from '../../hooks/useDeploymentsKeyboard'
import { useDeploymentsStream } from '../../hooks/useDeploymentsStream'
import {
  activeFilterCount,
  EMPTY_FILTERS,
  facetsFrom,
  matchesFilters,
  parseDeploymentsSearch,
  removeFilter,
  type DeploymentFilters,
  type DeploymentsSearch,
  type FilterKey,
  type UrlSearch,
  toUrlSearch,
  windowOf,
} from '../../lib/deploymentFilters'
import { flattenPages } from '../../lib/deploymentsCache'
import {
  nextFocusId,
  type DeploymentKeyAction,
} from '../../lib/deploymentsKeyboard'
import {
  deploymentKeys,
  deploymentsInfiniteOptions,
  deploymentsLaneOptions,
  deploymentsSummaryOptions,
} from '../../queries/deployments'
import { useBuildQueue } from '../../queries/buildQueue'
import { useBuildRunners } from '../../queries/buildRunners'
import { BuildQueueBanner } from '../buildQueue/BuildQueueBanner'
import { BuildQueueControls } from '../buildQueue/BuildQueueControls'
import { BuildQueuePanel } from '../buildQueue/BuildQueuePanel'
import { RunnersPanel } from '../buildRunners/RunnersPanel'
import { BuildingNowLane } from './BuildingNowLane'
import { CancelSupersededPopover } from './CancelSupersededPopover'
import {
  DeploymentList,
  DeploymentsSkeleton,
  LoadMore,
  VIRTUALIZE_AFTER,
} from './DeploymentList'
import { DeploymentsFilterBar } from './DeploymentsFilterBar'
import { DeploymentsSummary } from './DeploymentsSummary'
import { ShortcutsHelp } from './ShortcutsHelp'
import { pageProblems, pageState } from './deploymentsPageState'
import type { Deployment } from '../../types/deployment'

const SavedViewsMenu = lazy(() => import('../SavedViewsMenu'))
// The drawer and confirm dialog only mount after a click, so they stay off first paint.
const DeploymentDrawer = lazy(() =>
  import('./DeploymentDrawer').then((m) => ({ default: m.DeploymentDrawer })),
)
const ConfirmActionDialog = lazy(() =>
  import('./ConfirmActionDialog').then((m) => ({
    default: m.ConfirmActionDialog,
  })),
)

const AT_TOP_PX = 32
const MIN_AUTHOR_ROWS = 20
const WINDOW_ROWS = Number(import.meta.env.VITE_DEPLOYMENTS_WINDOW_ROWS) || 20

export interface DeploymentsPageProps {
  search: DeploymentsSearch
  onSearchChange: (next: UrlSearch) => void
  onViewApproval?: () => void
  /** Row clicks go to the deployment's own page when set; the drawer stays the fallback. */
  onOpenDetails?: (d: Deployment) => void
  /** Section tab strip shown under the page hero. */
  tabs?: ReactNode
  /** Deploys or previews, shown on the summary row. */
  viewSwitch?: ReactNode
  /** Delivery metrics, kept behind the summary disclosure. */
  metrics?: ReactNode
}

function filtersOf(s: DeploymentsSearch): DeploymentFilters {
  return {
    status: s.status,
    trigger: s.trigger,
    app: s.app,
    environment: s.environment,
    branch: s.branch,
    author: s.author,
    q: s.q,
    ...windowOf(s),
  }
}

export function DeploymentsPage({
  search,
  onSearchChange,
  onViewApproval,
  onOpenDetails,
  tabs,
  viewSwitch,
  metrics,
}: DeploymentsPageProps) {
  const { t } = useTranslation('deploys')
  const filters = filtersOf(search)
  const openId = search.d
  useEnvironmentScope()
  const listQuery = useInfiniteQuery(deploymentsInfiniteOptions(filters))
  const lane = useQuery(deploymentsLaneOptions())
  const summary = useQuery(deploymentsSummaryOptions())
  const actions = useDeploymentActions(onViewApproval)
  const [focusId, setFocusId] = useState('')
  const [addOpen, setAddOpen] = useState(false)
  const scrollRef = useRef<HTMLDivElement | null>(null)
  const topRef = useRef<HTMLDivElement | null>(null)

  const all = useMemo(() => flattenPages(listQuery.data), [listQuery.data])
  const rows = useMemo(
    () =>
      all.filter((d) =>
        matchesFilters(d, { ...EMPTY_FILTERS, author: filters.author }),
      ),
    [all, filters.author],
  )
  const laneRows = lane.data ?? []
  // Only a window of rows renders; a new filter set starts over.
  const filterKey = JSON.stringify(filters)
  const [win, setWin] = useState({ key: filterKey, size: WINDOW_ROWS })
  const size = win.key === filterKey ? win.size : WINDOW_ROWS
  const focusAt = rows.findIndex((d) => d.id === (focusId || openId))
  const visible = rows.slice(0, Math.max(size, focusAt + 1))
  const showMore = () => {
    const next = visible.length + WINDOW_ROWS
    setWin({ key: filterKey, size: next })
    if (next > rows.length && listQuery.hasNextPage) {
      void listQuery.fetchNextPage()
    }
  }
  const anyBuilding =
    laneRows.some((d) => d.status === 'building') ||
    rows.some((d) => d.status === 'building')
  const now = useNowTick(anyBuilding)

  const isAtTop = () => {
    const main = topRef.current?.closest('main')
    return (
      (main?.scrollTop ?? 0) < AT_TOP_PX &&
      (scrollRef.current?.scrollTop ?? 0) < AT_TOP_PX
    )
  }
  const stream = useDeploymentsStream(
    filters,
    deploymentKeys.list(filters, getProjectScope()),
    isAtTop,
  )

  const setFilters = (next: DeploymentFilters, d = openId) => {
    onSearchChange(toUrlSearch(next, d))
  }
  const setOpen = (id: string) => {
    onSearchChange(toUrlSearch(filters, id))
  }
  const toggle = (key: FilterKey, value: string) => {
    if (key === 'status' || key === 'trigger') {
      const has = filters[key].includes(value)
      setFilters({
        ...filters,
        [key]: has
          ? filters[key].filter((v) => v !== value)
          : [...filters[key], value],
      })
      return
    }
    setFilters({ ...filters, [key]: filters[key] === value ? '' : value })
  }

  const drawerRow = openId
    ? (all.find((d) => d.id === openId) ??
      laneRows.find((d) => d.id === openId))
    : undefined
  const openDetails = (id: string) => {
    const row =
      all.find((d) => d.id === id) ?? laneRows.find((d) => d.id === id)
    if (row && onOpenDetails) onOpenDetails(row)
    else setOpen(id)
  }
  const {
    hasNextPage,
    isFetching,
    isFetchingNextPage,
    isFetchNextPageError,
    fetchNextPage,
  } = listQuery
  const searching = openId !== '' && !drawerRow && (hasNextPage || isFetching)

  useEffect(() => {
    if (
      openId &&
      !drawerRow &&
      hasNextPage &&
      !isFetchingNextPage &&
      !isFetchNextPageError
    ) {
      void fetchNextPage()
    }
  }, [
    openId,
    drawerRow,
    hasNextPage,
    isFetchingNextPage,
    isFetchNextPageError,
    fetchNextPage,
  ])

  useEffect(() => {
    if (
      filters.author &&
      rows.length < MIN_AUTHOR_ROWS &&
      hasNextPage &&
      !isFetchingNextPage &&
      !isFetchNextPageError
    ) {
      void fetchNextPage()
    }
  }, [
    filters.author,
    rows.length,
    hasNextPage,
    isFetchingNextPage,
    isFetchNextPageError,
    fetchNextPage,
  ])

  const target = drawerRow ?? rows.find((d) => d.id === focusId)

  const onKey = (a: DeploymentKeyAction, e: KeyboardEvent) => {
    switch (a.type) {
      case 'move': {
        e.preventDefault()
        const id = nextFocusId(
          rows.map((d) => d.id),
          focusId || openId,
          a.delta,
        )
        setFocusId(id)
        if (openId && id) setOpen(id)
        return
      }
      case 'open':
        if (focusId) openDetails(focusId)
        return
      case 'close':
        setOpen('')
        return
      case 'add-filter':
        e.preventDefault()
        setAddOpen(true)
        return
      default:
        if (target) actions.request(a.type, target)
    }
  }
  useDeploymentsKeyboard(openId !== '', onKey)

  const showNew = () => {
    stream.flushPending()
    const main = topRef.current?.closest('main')
    main?.scrollTo({ top: 0 })
    scrollRef.current?.scrollTo({ top: 0 })
  }

  const filtered = activeFilterCount(filters) > 0
  const buildQueue = useBuildQueue().data
  const buildsActive =
    (buildQueue?.running.length ?? 0) + (buildQueue?.queued.length ?? 0) > 0
  const [queueOpen, setQueueOpen] = useState(false)
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const runners = useBuildRunners().data?.runners ?? []
  const loading = listQuery.isPending
  const hasHistory =
    rows.length > 0 ||
    Boolean(listQuery.hasNextPage) ||
    filtered ||
    listQuery.isError
  const state = pageState({ hasHistory, buildsActive })
  const problems = pageProblems({ streamState: stream.state, runners })
  const isEmpty = !loading && state === 'empty'
  const bannerSize = isEmpty ? 'hero' : 'compact'
  const idleChrome = !loading && state === 'idle'

  return (
    <PageTemplate
      title={t('page.title')}
      width="wide"
      banner={
        <PageBanner
          icon={<RocketGlassIcon size="1.4em" />}
          titleKey="deploys:banner.title"
          descriptionKey={
            isEmpty
              ? 'deploys:banner.description'
              : 'deploys:banner.compactDescription'
          }
          action={
            isEmpty ? (
              <Button
                size="sm"
                render={<Link to="/apps/new" />}
                nativeButton={false}
              >
                {t('page.emptyAction')}
              </Button>
            ) : loading ? null : (
              <>
                {problems.streamDown ? (
                  <StatusPill
                    size="sm"
                    tone="warning"
                    label={t('page.reconnecting')}
                  />
                ) : null}
                {problems.runnerProblem ? (
                  <StatusPill
                    size="sm"
                    tone="warning"
                    label={t('page.runnerProblem')}
                  />
                ) : null}
                <BuildQueueControls
                  idleExtras={{
                    onQueue: () => {
                      setQueueOpen(true)
                    },
                    onShortcuts: () => {
                      setShortcutsOpen(true)
                    },
                  }}
                />
                {buildsActive ? (
                  <>
                    <CancelSupersededPopover
                      apps={facetsFrom(all).app}
                      selected={filters.app}
                    />
                    <ShortcutsHelp />
                  </>
                ) : (
                  <>
                    <CancelSupersededPopover
                      apps={facetsFrom(all).app}
                      selected={filters.app}
                      open={queueOpen}
                      onOpenChange={setQueueOpen}
                    />
                    <ShortcutsHelp
                      open={shortcutsOpen}
                      onOpenChange={setShortcutsOpen}
                    />
                  </>
                )}
              </>
            )
          }
          illustration={<LazyDeploymentsDiagram size={bannerSize} />}
          size={bannerSize}
        />
      }
    >
      {isEmpty || loading ? null : tabs}
      <BuildQueueBanner />
      <div ref={topRef} className="hidden" />
      {!isEmpty && (
        <DeploymentsSummary
          lead={loading ? null : viewSwitch}
          metrics={metrics}
          summary={summary.data}
          loading={summary.isPending}
          failed={summary.isError}
          onNeedsAttention={() => {
            setFilters({ ...filters, status: ['held', 'failed', 'refused'] })
          }}
          onDay={(since, until) => {
            setFilters({ ...filters, since, until })
          }}
        />
      )}

      <BuildQueuePanel />
      {isEmpty || loading ? null : <RunnersPanel compact={idleChrome} />}
      <BuildingNowLane
        rows={laneRows}
        now={now}
        onOpen={openDetails}
        onCancel={(d) => {
          actions.request('cancel', d)
        }}
      />

      {!isEmpty && (
        <DeploymentsFilterBar
          filters={filters}
          facets={facetsFrom(all)}
          addOpen={addOpen}
          onAddOpenChange={setAddOpen}
          onSearch={(q) => {
            setFilters({ ...filters, q })
          }}
          onToggle={toggle}
          onSince={(since) => {
            setFilters({ ...filters, since, until: undefined })
          }}
          onRemove={(key, value) => {
            setFilters(removeFilter(filters, key, value))
          }}
          onClear={() => {
            setFilters(EMPTY_FILTERS)
          }}
          extra={
            <Suspense fallback={null}>
              <ExportCsvButton
                filename="deployments.csv"
                disabled={visible.length === 0}
                rows={() => deploymentRows(visible)}
              />
              <SavedViewsMenu
                list="deployments"
                current={{
                  q: filters.q,
                  status: filters.status.join(','),
                  app: filters.app,
                  env: filters.environment,
                }}
                onApply={(f) => {
                  setFilters(
                    filtersOf(
                      parseDeploymentsSearch({
                        q: f.q,
                        status: f.status,
                        app: f.app,
                        environment: f.env,
                      }),
                    ),
                  )
                }}
              />
            </Suspense>
          }
        />
      )}

      {/* One box, so the empty live region adds no page gap above the list. */}
      <div>
        <div aria-live="polite" className="min-h-0">
          {stream.pending.length > 0 && (
            <div className="sticky top-2 z-10 flex justify-center pb-2">
              <Button size="sm" onClick={showNew}>
                <ArrowUpGlassIcon size="1.4em" aria-hidden="true" />
                {t('page.newCount', { count: stream.pending.length })}
              </Button>
            </div>
          )}
        </div>
        {listQuery.isPending ? (
          <DeploymentsSkeleton />
        ) : listQuery.isError && all.length === 0 ? (
          <div role="alert">
            <EmptyState
              icon={
                <CircleAlertGlassIcon
                  className="text-tone-danger"
                  size="1.4em"
                />
              }
              title={t('page.loadFailed')}
              description={listQuery.error.message}
              action={
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    void listQuery.refetch()
                  }}
                >
                  {t('page.retry')}
                </Button>
              }
            />
          </div>
        ) : rows.length === 0 && !listQuery.hasNextPage ? (
          filtered ? (
            <EmptyState
              icon={<RocketGlassIcon size="1.4em" />}
              title={t('page.noMatch')}
              description={t('page.noMatchHint')}
              action={
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setFilters(EMPTY_FILTERS)
                  }}
                >
                  {t('page.clearFilters')}
                </Button>
              }
            />
          ) : (
            <>
              <EmptyState
                icon={<RocketGlassIcon size="1.4em" />}
                title={t('page.emptyTitle')}
                description={t('page.emptyDescription')}
                action={
                  state === 'empty' ? undefined : (
                    <Button
                      size="sm"
                      render={<Link to="/apps/new" />}
                      nativeButton={false}
                    >
                      {t('page.emptyAction')}
                    </Button>
                  )
                }
              />
              {state === 'empty' ? (
                <p className="text-center text-xs text-muted-foreground">
                  {t('page.emptyBuildsHint')}{' '}
                  <Link
                    to="/nodes"
                    search={{ builds: 1 }}
                    className="underline hover:text-foreground"
                  >
                    {t('page.emptyBuildsLink')}
                  </Link>
                </p>
              ) : null}
            </>
          )
        ) : (
          <div>
            <DeploymentList
              rows={visible}
              now={now}
              openId={openId}
              onNote={setOpen}
              focusId={focusId}
              onOpen={(id) => {
                setFocusId(id)
                openDetails(id)
              }}
              scrollRef={scrollRef}
            />
            <LoadMore
              hasNext={
                visible.length < rows.length || Boolean(listQuery.hasNextPage)
              }
              fetching={listQuery.isFetchingNextPage}
              failed={listQuery.isFetchNextPageError}
              // A virtualized list has a fixed height, so auto load would run away.
              auto={visible.length < VIRTUALIZE_AFTER}
              onLoad={showMore}
            />
          </div>
        )}
      </div>

      <Suspense fallback={null}>
        {openId ? (
          <DeploymentDrawer
            id={openId}
            deployment={drawerRow}
            searching={searching}
            now={now}
            onClose={() => {
              setOpen('')
            }}
            onAction={actions.request}
            onOpenDeployment={setOpen}
          />
        ) : null}
        {actions.pending ? (
          <ConfirmActionDialog
            action={actions.pending}
            busy={actions.busy}
            onConfirm={actions.confirm}
            onDismiss={actions.dismiss}
          />
        ) : null}
      </Suspense>
    </PageTemplate>
  )
}
