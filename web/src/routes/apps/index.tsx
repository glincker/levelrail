import { ExternalAppsCard } from '../../components/externalApps/ExternalAppsCard'
import { useExternalApps } from '../../queries/externalApps'
import { RecentlyDeletedCard } from '../../components/apps/RecentlyDeletedCard'
import {
  createFileRoute,
  Link,
  redirect,
  useNavigate,
} from '@tanstack/react-router'
import { pollMs } from '../../lib/pollTier'
import { useEnvironmentScope } from '../../lib/environmentScope'
import {
  keepPreviousData,
  useInfiniteQuery,
  useQuery,
} from '@tanstack/react-query'
import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { usePageTitle } from '../../hooks/usePageTitle'
import { usePinnedPages } from '../../hooks/usePinnedPages'
import { appPagePath, pinnedFirst } from '../../lib/appPins'
import { foldPreviews } from '../../lib/appPreviews'
import {
  DatabaseGlassIcon,
  DownloadGlassIcon,
  EllipsisGlassIcon,
  GitBranchGlassIcon,
  LayersGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { PageBanner } from '../../components/PageBanner'
import { LazyAppsDiagram } from '../../components/banners/LazyDiagrams'
import {
  appPagesQueryOptions,
  appsSummaryQueryOptions,
} from '../../queries/appPages'
import { Card } from '@/components/ui/card'
import { LoadMore } from '@/components/ui/load-more'
import { staticSitesQueryOptions } from '../../queries/staticSites'
import { RowSkeleton } from '../../components/AppRow'
import { StaticSitesCard } from '../../components/StaticSitesCard'
import { FilterChips, type ActiveFilter } from '../../components/FilterChips'
import { ListKeyboardHint } from '../../components/ListKeyboardHint'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { useCanDeploy } from '../../hooks/useCanDeploy'

const BulkActionsBar = lazy(() =>
  import('../../components/apps/BulkActionsBar').then((m) => ({
    default: m.BulkActionsBar,
  })),
)
import { AppsFilterBar } from '../../components/AppsFilterBar'
const BaseImageRebuildBanner = lazy(() =>
  import('../../components/apps/BaseImageRebuildBanner').then((m) => ({
    default: m.BaseImageRebuildBanner,
  })),
)
const SleepSchedulesSection = lazy(
  () => import('../../components/sleep/SleepSchedulesSection'),
)
const SleepCandidatesCard = lazy(
  () => import('../../components/sleep/SleepCandidatesCard'),
)
const FailingAppsCallout = lazy(
  () => import('../../components/apps/FailingAppsCallout'),
)
const PendingChangesBanner = lazy(() =>
  import('../../components/apps/PendingChangesBanner').then((m) => ({
    default: m.PendingChangesBanner,
  })),
)
const SavedViewsMenu = lazy(() => import('../../components/SavedViewsMenu'))
const ImportBundleDialog = lazy(
  () => import('../../components/apps/ImportBundleDialog'),
)
import {
  AppsStatusChips,
  ViewToggle,
} from '../../components/apps/AppsStatusChips'
import { AppsFirstRun } from '../../components/apps/AppsFirstRun'
import { EmptyState } from '../../components/ui/empty-state'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { AppsListBody, ListHeader } from '../../components/apps/AppsListBody'
import { AppsGroupBySelect } from '../../components/apps/AppsGroupBySelect'
import { AppsSortSelect } from '../../components/apps/AppsSortSelect'
import { loadGroupBy, storeGroupBy, type GroupBy } from '../../lib/appsGroup'
import { filtersActive, type AppListFilters } from '../../lib/appViews'
import {
  appFiltersFromSearch,
  appsSearchFrom,
  loadSortBy,
  loadStoredSearch,
  loadViewMode,
  parseAppsSearch,
  sortLoadedApps,
  storeSearch,
  storeSortBy,
  storeViewMode,
  type AppsSearch,
  type SortBy,
  type StatusFilter,
  type ViewMode,
} from '../../lib/appsListView'
import { Button } from '../../components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { routeErrorMessage } from '../../lib/apiError'
import { LabelFilterField } from '../../components/LabelFilterInput'
import { useLabelMatches } from '../../queries/resourceLabels'

// The loader primes the Query cache; the component only reads it. The
// list is virtualized unconditionally (project rule for lists that can
// exceed 50 items). Every filter sits in the URL so the command palette,
// shared links and saved views deep-link into a filtered list.
export const Route = createFileRoute('/apps/')({
  validateSearch: (search: Record<string, unknown>): AppsSearch =>
    parseAppsSearch(search),
  // A bare /apps visit reopens the last filtered view; chips keep it visible.
  beforeLoad: ({ search }) => {
    if (Object.keys(search).length > 0) return
    const last = loadStoredSearch()
    if (Object.keys(last).length === 0) return
    // eslint-disable-next-line @typescript-eslint/only-throw-error
    throw redirect({ to: '/apps', search: last, replace: true })
  },
  loaderDeps: ({ search }) => ({ status: search.status ?? null }),
  // Only the rows block the first paint; counts and static sites fill in after.
  loader: ({ context: { queryClient }, deps, location }) => {
    void queryClient.prefetchQuery(appsSummaryQueryOptions())
    void queryClient.prefetchQuery(staticSitesQueryOptions())
    // Filters stay out of loaderDeps (typing must not suspend), but a cold load asks for them.
    const search = parseAppsSearch(location.search)
    const filters = appFiltersFromSearch(search)
    return queryClient.ensureInfiniteQueryData(
      appPagesQueryOptions({
        status: deps.status,
        q: filters.query,
        environments: filters.environments,
        tags: filters.tags,
      }),
    )
  },
  component: AppListPage,
  pendingComponent: AppListPending,
  errorComponent: AppListError,
})

function AppListPage() {
  useEnvironmentScope()
  const { t } = useTranslation('common')
  usePageTitle(t('appsList.title', { defaultValue: 'Apps' }))
  const { data: staticSites } = useQuery(staticSitesQueryOptions())
  const hasExternalApps = (useExternalApps().data ?? []).length > 0
  const search = Route.useSearch()
  const status = search.status ?? null
  const labelSelector = search.labels ?? ''
  const navigate = useNavigate({ from: Route.fullPath })
  const filters = useMemo(() => appFiltersFromSearch(search), [search])
  const writeSearch = (next: AppsSearch) => {
    storeSearch(next)
    void navigate({ search: next, replace: true })
  }
  const setFilters = (next: AppListFilters) => {
    writeSearch(appsSearchFrom(next, status, labelSelector))
  }
  const pageParams = useMemo(
    () => ({
      status,
      q: filters.query,
      environments: filters.environments,
      tags: filters.tags,
    }),
    [status, filters.query, filters.environments, filters.tags],
  )
  const pages = useInfiniteQuery({
    ...appPagesQueryOptions(pageParams),
    refetchInterval: pollMs('active'),
    placeholderData: keepPreviousData,
  })
  const { data: summary, isPending: summaryPending } = useQuery({
    ...appsSummaryQueryOptions(),
    refetchInterval: pollMs('active'),
  })
  const apps = useMemo(
    () => pages.data?.pages.flatMap((p) => p.items) ?? [],
    [pages.data],
  )
  const filteredTotal = pages.data?.pages.at(-1)?.total ?? 0
  const totalApps = summary?.total ?? filteredTotal
  const [selected, setSelected] = useState<string[]>([])
  const [mode, setMode] = useState<ViewMode>(loadViewMode)
  const [groupBy, setGroupBy] = useState<GroupBy>(loadGroupBy)

  const environments = useMemo(
    () => Object.keys(summary?.by_environment ?? {}).sort(),
    [summary],
  )
  const counts = useMemo(
    () =>
      summary === undefined
        ? null
        : {
            running: summary.running ?? 0,
            deploying: summary.deploying ?? 0,
            failing: summary.failing ?? 0,
            stopped: summary.stopped ?? 0,
            asleep: summary.asleep ?? 0,
          },
    [summary],
  )
  const setLabelSelector = (next: string) => {
    writeSearch(appsSearchFrom(filters, status, next))
  }
  const labelMatches = useLabelMatches('apps', labelSelector)
  const [sortBy, setSortBy] = useState<SortBy>(loadSortBy)
  const { pinned } = usePinnedPages()
  const sortedApps = useMemo(
    () =>
      sortLoadedApps(
        labelMatches.data
          ? apps.filter((app) => labelMatches.data.has(app.name))
          : apps,
        sortBy,
      ),
    [apps, labelMatches.data, sortBy],
  )
  const pinnedPaths = new Set(pinned.map((p) => p.path))
  const matchedApps = pinnedFirst(sortedApps, (app) =>
    pinnedPaths.has(appPagePath(app.name)),
  )
  const [showPreviews, setShowPreviews] = useState(false)
  const { visible: filteredApps, previews: previewCount } = foldPreviews(
    matchedApps,
    showPreviews,
  )

  // A bulk action must never reach a row the current filter hides.
  const selectionScope = JSON.stringify([
    filters,
    status,
    labelSelector,
    showPreviews,
  ])
  const [selectedIn, setSelectedIn] = useState(selectionScope)
  if (selectedIn !== selectionScope) {
    setSelectedIn(selectionScope)
    setSelected([])
  }

  const setStatus = (next: StatusFilter) => {
    writeSearch(appsSearchFrom(filters, next, labelSelector))
  }
  const currentView = {
    q: search.q ?? '',
    status: search.status ?? '',
    env: search.env ?? '',
    tags: search.tags ?? '',
    labels: labelSelector,
  }
  const applyView = (f: Record<string, string>) => {
    writeSearch(parseAppsSearch(f))
  }
  const changeMode = (next: ViewMode) => {
    storeViewMode(next)
    setMode(next)
  }
  const toggleSelected = (name: string, checked: boolean) => {
    setSelected((prev) =>
      checked ? [...new Set([...prev, name])] : prev.filter((n) => n !== name),
    )
  }
  const selectMany = (names: string[], checked: boolean) => {
    setSelected((prev) =>
      checked
        ? [...new Set([...prev, ...names])]
        : prev.filter((n) => !names.includes(n)),
    )
  }
  const allVisibleSelected =
    filteredApps.length > 0 &&
    filteredApps.every((app) => selected.includes(app.name))
  const narrowed = filtersActive(filters) || status !== null
  const { t: tf } = useTranslation('uiShared')
  const { t: tr } = useTranslation('appRows')
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  const canDeploy = useCanDeploy()
  const clearAll = () => {
    writeSearch({})
  }
  const activeFilters: ActiveFilter[] = [
    ...(status
      ? [
          {
            id: 'status',
            label: tf('filterChips.status', { value: status }),
            onRemove: () => {
              setStatus(null)
            },
          },
        ]
      : []),
    ...(filters.query
      ? [
          {
            id: 'q',
            label: tf('filterChips.search', { value: filters.query }),
            onRemove: () => {
              setFilters({ ...filters, query: '' })
            },
          },
        ]
      : []),
    ...filters.tags.map((tag) => ({
      id: `tag:${tag}`,
      label: tf('filterChips.tag', { value: tag }),
      onRemove: () => {
        setFilters({ ...filters, tags: filters.tags.filter((x) => x !== tag) })
      },
    })),
    ...filters.environments.map((env) => ({
      id: `env:${env}`,
      label: tf('filterChips.environment', { value: env }),
      onRemove: () => {
        setFilters({
          ...filters,
          environments: filters.environments.filter((x) => x !== env),
        })
      },
    })),
    ...(labelSelector
      ? [
          {
            id: 'labels',
            label: tf('filterChips.labels', { value: labelSelector }),
            onRemove: () => {
              setLabelSelector('')
            },
          },
        ]
      : []),
  ]

  // Hide the count until the first page lands so it never reads "0 apps" mid-load.
  const countLabel =
    totalApps === 0 || pages.isPending
      ? undefined
      : t('appsList.count', {
          defaultValue: '{{count}} apps',
          count: filteredTotal,
          total: totalApps,
          context: narrowed ? 'filtered' : undefined,
        })

  // Unknown counts must not flash the first run screen.
  const noApps =
    totalApps === 0 &&
    !hasExternalApps &&
    !summaryPending &&
    !pages.isPending &&
    staticSites?.length === 0
  const bannerSize = noApps ? 'hero' : 'compact'
  const newAppButton = (
    <Button size="sm" render={<Link to="/apps/new" />} nativeButton={false}>
      <PlusGlassIcon size="1.4em" />
      {t('appsList.newApp', { defaultValue: 'New app' })}
    </Button>
  )
  // The empty page keeps one primary plus one overflow, not five buttons.
  const emptyActions = (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              size="sm"
              variant="outline"
              aria-label={t('appsList.moreActions')}
            />
          }
        >
          <EllipsisGlassIcon size="1.4em" />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem
            render={<Link to="/migrate" />}
            nativeButton={false}
          >
            <DownloadGlassIcon size="1.4em" />
            {t('appsList.import', { defaultValue: 'Import' })}
          </DropdownMenuItem>
          <DropdownMenuItem
            render={<Link to="/settings/github-app" />}
            nativeButton={false}
          >
            <GitBranchGlassIcon size="1.4em" />
            {t('appsList.connectGit', { defaultValue: 'Connect Git' })}
          </DropdownMenuItem>
          <DropdownMenuItem
            render={<Link to="/databases" />}
            nativeButton={false}
          >
            <DatabaseGlassIcon size="1.4em" />
            {t('appsList.newDatabase', { defaultValue: 'New database' })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Suspense fallback={null}>
        <ImportBundleDialog />
      </Suspense>
      {newAppButton}
    </>
  )
  const headerActions = noApps ? (
    emptyActions
  ) : (
    <>
      {selected.length > 0 || (narrowed && filteredApps.length > 0) ? (
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setSelected(
              allVisibleSelected ? [] : filteredApps.map((a) => a.name),
            )
          }}
        >
          {allVisibleSelected
            ? t('appsList.deselectAll', {
                defaultValue: 'Deselect all',
              })
            : t('appsList.selectAll', { defaultValue: 'Select all' })}
        </Button>
      ) : null}
      {totalApps > 0 ? (
        <span>
          <ViewToggle mode={mode} onChange={changeMode} />
        </span>
      ) : null}
      {totalApps > 0 ? (
        <AppsSortSelect
          value={sortBy}
          onChange={(next) => {
            storeSortBy(next)
            setSortBy(next)
          }}
        />
      ) : null}
      {totalApps > 0 ? (
        <AppsGroupBySelect
          value={groupBy}
          onChange={(next) => {
            storeGroupBy(next)
            setGroupBy(next)
          }}
        />
      ) : null}
      <Button
        size="sm"
        variant="outline"
        render={<Link to="/databases" />}
        nativeButton={false}
      >
        <DatabaseGlassIcon size="1.4em" />
        {t('appsList.newDatabase', { defaultValue: 'New database' })}
      </Button>
      <Suspense fallback={null}>
        <ImportBundleDialog />
      </Suspense>
      {newAppButton}
    </>
  )

  return (
    <PageTemplate
      title={t('appsList.title', { defaultValue: 'Apps' })}
      description={countLabel}
      actions={headerActions}
      banner={
        <PageBanner
          icon={<LayersGlassIcon size="1.4em" />}
          titleKey="common:appsList.title"
          descriptionKey={
            noApps
              ? 'common:appsList.banner.description'
              : 'common:appsList.banner.compactDescription'
          }
          descriptionText={noApps ? undefined : countLabel}
          action={headerActions}
          illustration={<LazyAppsDiagram size={bannerSize} />}
          size={bannerSize}
        />
      }
    >
      {totalApps > 0 ? (
        <div className="space-y-3">
          {counts && counts.failing > 0 && status !== 'failing' ? (
            <Suspense fallback={null}>
              <FailingAppsCallout
                count={counts.failing}
                onShow={() => {
                  setStatus('failing')
                }}
              />
            </Suspense>
          ) : null}
          <div className="flex flex-wrap items-center gap-2">
            <AppsStatusChips
              counts={counts}
              active={status}
              onChange={setStatus}
            />
            <div className="min-w-0 flex-1 basis-72">
              <AppsFilterBar
                filters={filters}
                environments={environments}
                onChange={setFilters}
              />
            </div>
            <LabelFilterField
              value={labelSelector}
              onChange={setLabelSelector}
              invalid={labelMatches.isError}
            />
            {previewCount > 0 ? (
              <Button
                size="sm"
                variant="outline"
                aria-pressed={showPreviews}
                onClick={() => {
                  setShowPreviews(!showPreviews)
                  // Bulk actions must not reach rows that are no longer shown.
                  if (showPreviews) {
                    const hidden = apps
                      .filter((a) => a.preview_of)
                      .map((a) => a.name)
                    selectMany(hidden, false)
                  }
                }}
              >
                {showPreviews
                  ? t('appsList.hidePreviews')
                  : t('appsList.showPreviews', { total: previewCount })}
              </Button>
            ) : null}
            <Suspense fallback={null}>
              <SavedViewsMenu
                list="apps"
                current={currentView}
                onApply={applyView}
              />
            </Suspense>
          </div>
          <FilterChips
            filters={activeFilters}
            shown={filteredApps.length}
            total={totalApps}
            onClearAll={clearAll}
          />
          {sortBy !== 'name' && apps.length < filteredTotal ? (
            <p className="text-xs text-muted-foreground" role="status">
              {tr('sort.loadedOnly', { count: apps.length })}
            </p>
          ) : null}
          <ListKeyboardHint open={hintOpen} onClose={closeHint} />
        </div>
      ) : null}
      <Suspense fallback={null}>
        <BaseImageRebuildBanner canAct={canDeploy} />
        <PendingChangesBanner canAct={canDeploy} />
      </Suspense>
      {noApps ? (
        <AppsFirstRun />
      ) : pages.isPending ? (
        <AppListRowsPending />
      ) : matchedApps.length === 0 ? (
        // FilterChips already renders its own empty state when chips are active.
        totalApps > 0 && !summaryPending && activeFilters.length === 0 ? (
          <EmptyState
            kind="no-results"
            icon={<LayersGlassIcon className="size-6" />}
            title={t('appsList.noMatchTitle')}
            description={t('appsList.noMatchBody', { total: totalApps })}
            action={
              <Button size="sm" variant="outline" onClick={clearAll}>
                {t('appsList.clearFilters')}
              </Button>
            }
          />
        ) : null
      ) : (
        <div ref={setListContainer} className="contents">
          <AppsListBody
            apps={filteredApps}
            mode={mode}
            selected={selected}
            onSelect={toggleSelected}
            groupBy={groupBy}
            onSelectMany={selectMany}
          />
          <LoadMore
            loaded={matchedApps.length}
            total={filteredTotal}
            loading={pages.isFetchingNextPage}
            onLoadMore={() => {
              void pages.fetchNextPage()
            }}
          />
        </div>
      )}
      <ExternalAppsCard />
      <StaticSitesCard />
      <Suspense fallback={null}>
        <SleepCandidatesCard />
        <SleepSchedulesSection />
      </Suspense>
      <RecentlyDeletedCard />
      {selected.length > 0 ? (
        <Suspense fallback={null}>
          <BulkActionsBar
            selected={selected}
            canAct={canDeploy}
            onClear={() => {
              setSelected([])
            }}
            onKeep={setSelected}
          />
        </Suspense>
      ) : null}
    </PageTemplate>
  )
}

function AppListRowsPending() {
  return (
    <Card className="gap-0 py-0">
      <ListHeader />
      {Array.from({ length: 6 }, (_, i) => (
        <RowSkeleton key={i} />
      ))}
    </Card>
  )
}

function AppListPending() {
  return (
    <PageTemplate title="Apps">
      <AppListRowsPending />
    </PageTemplate>
  )
}

function AppListError({ error }: { error: unknown }) {
  const { t } = useTranslation('common')
  return (
    <PageTemplate title={t('appsList.title', { defaultValue: 'Apps' })}>
      <Alert variant="destructive">
        <AlertDescription className="space-y-2">
          <p>
            {t('appsList.errorBody', {
              defaultValue: 'The app list could not be loaded. {{message}}',
              message: routeErrorMessage(error),
            })}
          </p>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              globalThis.location.reload()
            }}
          >
            {t('appsList.retry', { defaultValue: 'Retry' })}
          </Button>
        </AlertDescription>
      </Alert>
    </PageTemplate>
  )
}
