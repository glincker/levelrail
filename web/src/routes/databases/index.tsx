import {
  lazy,
  Suspense,
  useCallback,
  useMemo,
  useState,
  type KeyboardEvent,
} from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { usePageTitle } from '../../hooks/usePageTitle'
import { RecentlyDeletedCard } from '../../components/apps/RecentlyDeletedCard'
import { Checkbox } from '@/components/ui/checkbox'
import { cn } from '@/lib/utils'
import { LoadMore } from '@/components/ui/load-more'
import { ViewToggle } from '../../components/apps/AppsStatusChips'
import { FilterChips, type ActiveFilter } from '../../components/FilterChips'
import { ListKeyboardHint } from '../../components/ListKeyboardHint'
import { usePersistedFlag } from '../../hooks/usePersistedFlag'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { routeErrorMessage } from '../../lib/apiError'
import { databaseListQueryOptions } from '../../queries/databases'
import { LabelFilterField } from '../../components/LabelFilterInput'
import { useLabelMatches } from '../../queries/resourceLabels'
import {
  DatabasesError,
  DatabasesPage,
  DatabasesPending,
  DatabasesShell,
} from '../../components/DatabasesPage'
import { DatabaseCards } from '../../components/DatabaseCards'
import { DatabasesTable } from '../../components/DatabasesTable'
import { CopyListView } from '../../components/CopyListView'
import {
  DatabasesFilterBar,
  DatabasesStatusStrip,
} from '../../components/DatabasesFilterBar'
import { DatabasesBulkBar } from '../../components/DatabasesBulkBar'
const SavedViewsMenu = lazy(() => import('../../components/SavedViewsMenu'))
import {
  DATABASES_CARDS_KEY,
  EMPTY_DB_FILTERS,
  countByLocation,
  countByStatus,
  databaseViewFilter,
  engineOptions,
  filterDatabases,
  filtersFromSearch,
  tagOptions,
  parseDatabasesSearch,
  searchFromFilters,
  type DatabaseListFilters,
} from '../../lib/databasesFilter'

// Loader primes the cache; the component reads it via useSuspenseQuery.
// Filters live in the URL so a filtered list can be linked and survives reloads.
const SleepSchedulesSection = lazy(
  () => import('../../components/sleep/SleepSchedulesSection'),
)

const UpgradeSummaryStrip = lazy(() =>
  import('../../components/databases/UpgradeSummaryStrip').then((m) => ({
    default: m.UpgradeSummaryStrip,
  })),
)

export const Route = createFileRoute('/databases/')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(databaseListQueryOptions()),
  validateSearch: parseDatabasesSearch,
  component: DatabaseListPage,
  pendingComponent: DatabasesPending,
  errorComponent: DatabaseListError,
})

function isTyping(target: EventTarget): boolean {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable ||
      ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))
  )
}

const ROWS_PER_PAGE = 100

function DatabaseListPage() {
  useEnvironmentScope()
  const { t } = useTranslation('databases')
  usePageTitle(t('list.title'))
  const { data: databases } = useSuspenseQuery(databaseListQueryOptions())
  const search = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const filters = useMemo(() => filtersFromSearch(search), [search])
  const [labelSelector, setLabelSelector] = useState('')
  const [cards, setCards] = usePersistedFlag(DATABASES_CARDS_KEY, false)
  const [selected, setSelected] = useState<string[]>([])
  const labelMatches = useLabelMatches('databases', labelSelector)
  const { t: tf } = useTranslation('uiShared')
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()

  const labelled = useMemo(
    () =>
      labelMatches.data
        ? databases.filter((db) => labelMatches.data.has(db.name))
        : databases,
    [databases, labelMatches.data],
  )
  const engines = useMemo(() => engineOptions(databases), [databases])
  const tags = useMemo(() => tagOptions(databases), [databases])
  const where = useMemo(() => countByLocation(labelled), [labelled])
  const counts = useMemo(() => countByStatus(labelled), [labelled])
  const shown = useMemo(
    () => filterDatabases(labelled, filters),
    [labelled, filters],
  )
  const [limit, setLimit] = useState(ROWS_PER_PAGE)
  const visible = useMemo(() => shown.slice(0, limit), [shown, limit])
  const loadMore = useCallback(() => {
    setLimit((n) => n + ROWS_PER_PAGE)
  }, [])
  const selectedRows = useMemo(
    () => visible.filter((db) => selected.includes(db.name)),
    [visible, selected],
  )

  if (databases.length === 0) {
    return (
      <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
        <DatabasesPage
          databases={databases}
          onPickEngine={(engine) => {
            void navigate({ search: { create: '1', engine }, replace: true })
          }}
        />
        <RecentlyDeletedCard kind="database" />
      </div>
    )
  }

  const setFilters = (next: DatabaseListFilters) => {
    void navigate({
      search: (prev) => ({
        ...(prev.create ? { create: prev.create } : {}),
        ...searchFromFilters(next),
      }),
      replace: true,
    })
  }
  const clearAll = () => {
    setFilters(EMPTY_DB_FILTERS)
    setLabelSelector('')
  }
  const activeFilters: ActiveFilter[] = [
    ...(filters.status
      ? [
          {
            id: 'status',
            label: tf('filterChips.status', { value: filters.status }),
            onRemove: () => {
              setFilters({ ...filters, status: null })
            },
          },
        ]
      : []),
    ...(filters.location
      ? [
          {
            id: 'location',
            label: t(`location.short.${filters.location}`),
            onRemove: () => {
              setFilters({ ...filters, location: null })
            },
          },
        ]
      : []),
    ...(filters.q
      ? [
          {
            id: 'q',
            label: tf('filterChips.search', { value: filters.q }),
            onRemove: () => {
              setFilters({ ...filters, q: '' })
            },
          },
        ]
      : []),
    ...filters.engines.map((engine) => ({
      id: `engine:${engine}`,
      label: tf('filterChips.engine', { value: engine }),
      onRemove: () => {
        setFilters({
          ...filters,
          engines: filters.engines.filter((x) => x !== engine),
        })
      },
    })),
    ...filters.tags.map((tag) => ({
      id: `tag:${tag}`,
      label: tf('filterChips.tag', { value: tag }),
      onRemove: () => {
        setFilters({
          ...filters,
          tags: filters.tags.filter((x) => x !== tag),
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
  const allSelected =
    visible.length > 0 && selectedRows.length === visible.length
  const toggleAll = (on: boolean) => {
    setSelected(on ? visible.map((db) => db.name) : [])
  }
  // Mod+A inside the list selects every shown row, like a file manager.
  const onListKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if ((e.metaKey || e.ctrlKey) && e.key === 'a' && !isTyping(e.target)) {
      e.preventDefault()
      toggleAll(!allSelected)
    }
  }

  return (
    <DatabasesShell
      size="compact"
      empty={false}
      summary={
        where.local === labelled.length
          ? t('list.count', { count: labelled.length })
          : t('list.summary', {
              total: labelled.length,
              local: where.local,
              node: where.node,
              hosted: where.hosted,
            })
      }
    >
      <div className="flex flex-col gap-3">
        <Suspense fallback={null}>
          <UpgradeSummaryStrip />
        </Suspense>
        <div className="flex flex-wrap items-center gap-2">
          <DatabasesStatusStrip
            counts={counts}
            active={filters.status}
            onChange={(status) => {
              setFilters({ ...filters, status })
            }}
          />
          <DatabasesFilterBar
            filters={filters}
            engines={engines}
            locations={where}
            tags={tags}
            onChange={setFilters}
          />
          <CopyListView
            resource="databases"
            partial={
              filters.q !== '' ||
              filters.status !== null ||
              filters.location !== null ||
              filters.engines.length > 0 ||
              filters.tags.length > 0 ||
              labelSelector !== ''
            }
          />
          <LabelFilterField
            value={labelSelector}
            onChange={setLabelSelector}
            invalid={labelMatches.isError}
          />
          <Suspense fallback={null}>
            <SavedViewsMenu
              list="databases"
              current={databaseViewFilter(filters, labelSelector)}
              onApply={(f) => {
                setFilters(filtersFromSearch(parseDatabasesSearch(f)))
                setLabelSelector(f.labels ?? '')
              }}
            />
          </Suspense>
          <div className="ml-auto">
            <ViewToggle
              mode={cards ? 'grid' : 'table'}
              onChange={(next) => {
                setCards(next === 'grid')
              }}
            />
          </div>
        </div>
        <FilterChips
          filters={activeFilters}
          shown={shown.length}
          total={databases.length}
          onClearAll={clearAll}
        />
        <ListKeyboardHint open={hintOpen} onClose={closeHint} />
        {shown.length === 0 ? null : (
          <div
            ref={setListContainer}
            onKeyDown={onListKeyDown}
            className="flex flex-col gap-2"
          >
            {/* The table header holds this checkbox from md up. */}
            <label
              className={cn(
                'flex w-fit items-center gap-2 text-sm text-muted-foreground',
                !cards && 'md:hidden',
              )}
            >
              <Checkbox
                checked={allSelected}
                indeterminate={selectedRows.length > 0 && !allSelected}
                onCheckedChange={toggleAll}
              />
              {t('bulk.selectAll', { count: visible.length })}
            </label>
            {cards ? (
              <DatabaseCards databases={visible} />
            ) : (
              <DatabasesTable
                databases={visible}
                selected={selected}
                onSelectAll={toggleAll}
                onSelect={(name, checked) => {
                  setSelected((cur) =>
                    checked ? [...cur, name] : cur.filter((n) => n !== name),
                  )
                }}
              />
            )}
            <LoadMore
              loaded={visible.length}
              total={shown.length}
              loading={false}
              onLoadMore={loadMore}
            />
          </div>
        )}
      </div>
      <Suspense fallback={null}>
        <SleepSchedulesSection />
      </Suspense>
      <RecentlyDeletedCard kind="database" />
      <DatabasesBulkBar
        selected={selectedRows}
        onClear={() => {
          setSelected([])
        }}
      />
    </DatabasesShell>
  )
}

function DatabaseListError({ error }: { error: unknown }) {
  return <DatabasesError message={routeErrorMessage(error)} />
}
