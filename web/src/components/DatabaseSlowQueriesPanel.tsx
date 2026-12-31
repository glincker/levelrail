import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { Link } from '@tanstack/react-router'
import {
  ChevronDownGlassIcon,
  ChevronUpGlassIcon,
  GaugeGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { useDatabase } from '../queries/databases'
import {
  useDatabaseSlowQueries,
  useDatabaseSlowQueryGroups,
} from '../queries/databaseSlowQueries'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
  type TimeRangeKey,
} from '../lib/timeRange'
import type { SlowQueryEntry } from '../types/slowQueries'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { EmptyState } from './ui/empty-state'
import { Skeleton } from './ui/skeleton'
import { SlowQueryGroupsTable } from './SlowQueryGroupsTable'
import { TimeRangeControls } from './TimeRangeControls'
import { ResponsiveTable, type ResponsiveColumn } from './ui/responsive-table'
import { LoadError } from './LoadError'
import { SlowQueryChart } from './SlowQueryChart'
import { formatDateTime, formatNumber } from '@/lib/formatDate'

// Slow query log viewer for a Postgres/MySQL database, the slow-query
// counterpart to DatabaseLogSearchPanel: same time-range presets and
// refresh button, but a sortable/filterable table instead of a raw log
// line viewer, since GET /api/v1/databases/{name}/slow-queries
// (internal/api/database_slow_queries.go) already returns structured
// entries (timestamp, duration, query, rows examined) rather than plain
// text lines. Fetches a bounded page (MAX_FETCH_LIMIT) and sorts/filters
// it client-side: the server already caps how much history is parsed per
// request (internal/api/database_slow_queries.go's own limit/offset), so
// this stays a "one bounded page" view, not a paginated table.
//
// Other engines (Redis, MongoDB, KeyDB, Dragonfly, ClickHouse) have no
// slow-query-log support server-side; this renders an explanatory empty
// state instead of firing a request that would 400.

const SUPPORTED_ENGINES = new Set(['postgres', 'mysql', 'mariadb'])
const MAX_FETCH_LIMIT = 500
const MAX_QUERY_PREVIEW_CHARS = 300

type SortField = 'duration_ms' | 'timestamp'
type SortDir = 'asc' | 'desc'

function SlowQueriesSkeleton() {
  return (
    <div
      className="space-y-1.5 rounded-lg border border-border p-3"
      aria-hidden="true"
    >
      {['w-3/4', 'w-1/2', 'w-5/6', 'w-2/3', 'w-1/3'].map((width, i) => (
        <Skeleton key={i} className={`h-4 ${width}`} />
      ))}
    </div>
  )
}

export function DatabaseSlowQueriesPanel({
  databaseName,
}: {
  databaseName: string
}) {
  const { t } = useTranslation('databases')
  const { data: database } = useDatabase(databaseName)
  const engine = database?.engine ?? ''
  const supported = SUPPORTED_ENGINES.has(engine)

  const [rangeKey, setRangeKey] = useState<TimeRangeKey>(DEFAULT_TIME_RANGE_KEY)
  const [refreshNonce, setRefreshNonce] = useState(0)
  const [minDurationMs, setMinDurationMs] = useState('')
  const [sortField, setSortField] = useState<SortField>('duration_ms')
  const [sortDir, setSortDir] = useState<SortDir>('desc')
  const [grouped, setGrouped] = useState(false)

  const range = useMemo(
    () => resolveTimeRange(rangeKey),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rangeKey, refreshNonce],
  )

  const { data, isLoading, error, refetch } = useDatabaseSlowQueries(
    databaseName,
    {
      from: range.from,
      to: range.to,
      limit: MAX_FETCH_LIMIT,
    },
  )
  const total = data?.total ?? 0
  const groups = useDatabaseSlowQueryGroups(
    databaseName,
    { from: range.from, to: range.to, limit: MAX_FETCH_LIMIT },
    supported && grouped,
  )

  const minDurationNum =
    minDurationMs.trim() === '' ? undefined : Number(minDurationMs)
  const filtered = useMemo(() => {
    let out = data?.entries ?? []
    if (minDurationNum !== undefined && !Number.isNaN(minDurationNum)) {
      out = out.filter((e) => e.duration_ms >= minDurationNum)
    }
    return [...out].sort((a, b) => {
      const av =
        sortField === 'duration_ms' ? a.duration_ms : Date.parse(a.timestamp)
      const bv =
        sortField === 'duration_ms' ? b.duration_ms : Date.parse(b.timestamp)
      return sortDir === 'asc' ? av - bv : bv - av
    })
  }, [data, minDurationNum, sortField, sortDir])

  function toggleSort(field: SortField) {
    if (sortField === field) {
      setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
    } else {
      setSortField(field)
      setSortDir('desc')
    }
  }

  const rows = useMemo(
    () =>
      filtered.map((entry, i) => ({ id: `${entry.timestamp}-${i}`, entry })),
    [filtered],
  )
  const columns = buildColumns(sortField, sortDir, toggleSort, databaseName, t)

  return (
    <section id="slow-queries" className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <GaugeGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('slowQueries.title')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('slowQueries.help')}
          </p>
        </div>
        {supported ? (
          <TimeRangeControls
            rangeKey={rangeKey}
            onRangeChange={setRangeKey}
            onRefresh={() => {
              setRefreshNonce((n) => n + 1)
            }}
          />
        ) : null}
      </div>

      {!supported ? (
        <EmptyState
          className="mt-3"
          icon={<GaugeGlassIcon className="size-6" />}
          title={t('slowQueries.unsupportedTitle')}
          description={
            engine
              ? t('slowQueries.unsupportedBody', { engine })
              : t('slowQueries.loadingDetails')
          }
        />
      ) : (
        <>
          <div className="mt-3 flex gap-1">
            {[false, true].map((value) => (
              <Button
                key={String(value)}
                size="xs"
                variant={grouped === value ? 'secondary' : 'ghost'}
                aria-pressed={grouped === value}
                onClick={() => {
                  setGrouped(value)
                }}
              >
                {t(value ? 'slowQueries.viewGrouped' : 'slowQueries.viewList')}
              </Button>
            ))}
          </div>
          {grouped ? (
            <div className="mt-3">
              {groups.isLoading ? (
                <SlowQueriesSkeleton />
              ) : groups.error ? (
                <LoadError
                  error={groups.error}
                  onRetry={() => void groups.refetch()}
                />
              ) : (
                <SlowQueryGroupsTable
                  databaseName={databaseName}
                  groups={groups.data?.groups ?? []}
                />
              )}
            </div>
          ) : (
            <>
              <div className="mt-3 flex flex-wrap items-center gap-2">
                <div className="relative w-40">
                  <Input
                    type="number"
                    min={0}
                    value={minDurationMs}
                    onChange={(e) => {
                      setMinDurationMs(e.target.value)
                    }}
                    placeholder={t('slowQueries.minDurationPlaceholder')}
                    aria-label={t('slowQueries.minDurationLabel')}
                  />
                  {minDurationMs ? (
                    <button
                      type="button"
                      onClick={() => {
                        setMinDurationMs('')
                      }}
                      aria-label={t('slowQueries.clearMinDuration')}
                      className="absolute top-1/2 right-2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                    >
                      <XGlassIcon className="size-5" aria-hidden="true" />
                    </button>
                  ) : null}
                </div>
              </div>

              <div className="mt-3">
                {isLoading ? (
                  <SlowQueriesSkeleton />
                ) : error ? (
                  <LoadError error={error} onRetry={() => void refetch()} />
                ) : filtered.length === 0 ? (
                  <EmptyState
                    icon={<GaugeGlassIcon className="size-6" />}
                    title={t('slowQueries.emptyTitle')}
                    description={t('slowQueries.emptyBody')}
                  />
                ) : (
                  <>
                    <p className="mb-1.5 px-1 text-xs text-muted-foreground">
                      {t('slowQueries.inRange', {
                        shown: formatNumber(filtered.length),
                        total: formatNumber(total),
                      })}
                      {minDurationNum !== undefined
                        ? ` ${t('slowQueries.atLeast', { ms: minDurationNum })}`
                        : ''}
                    </p>
                    <SlowQueryChart entries={filtered} />
                    <div className="mb-2 flex items-center gap-3 text-xs text-muted-foreground md:hidden">
                      <span>{t('slowQueries.sortBy')}</span>
                      <SortHeader
                        field="timestamp"
                        label={t('slowQueries.timestamp')}
                        sortField={sortField}
                        sortDir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortHeader
                        field="duration_ms"
                        label={t('slowQueries.duration')}
                        sortField={sortField}
                        sortDir={sortDir}
                        onToggle={toggleSort}
                      />
                    </div>
                    <ResponsiveTable
                      rows={rows}
                      columns={columns}
                      getRowId={(r) => r.id}
                      ariaLabel={t('slowQueries.tableLabel')}
                      scrollHeightClass="max-h-[60vh]"
                    />
                  </>
                )}
              </div>
            </>
          )}
        </>
      )}
    </section>
  )
}

// SortHeader is declared at module scope, not inside
// DatabaseSlowQueriesPanel: a component defined inside a render function
// is re-created (and loses any state) on every re-render, which
// react-hooks/static-components flags. sortField/sortDir/onToggle come in
// as props instead of closing over DatabaseSlowQueriesPanel's own state.
function SortHeader({
  field,
  label,
  sortField,
  sortDir,
  onToggle,
}: {
  field: SortField
  label: string
  sortField: SortField
  sortDir: SortDir
  onToggle: (field: SortField) => void
}) {
  const active = sortField === field
  return (
    <button
      type="button"
      onClick={() => {
        onToggle(field)
      }}
      className="inline-flex items-center gap-1 font-medium hover:text-foreground"
      aria-sort={
        active ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'
      }
    >
      {label}
      {active ? (
        sortDir === 'asc' ? (
          <ChevronUpGlassIcon className="size-4.5" aria-hidden="true" />
        ) : (
          <ChevronDownGlassIcon className="size-4.5" aria-hidden="true" />
        )
      ) : null}
    </button>
  )
}

interface SlowRow {
  id: string
  entry: SlowQueryEntry
}

function buildColumns(
  sortField: SortField,
  sortDir: SortDir,
  onToggle: (field: SortField) => void,
  databaseName: string,
  t: TFunction<'databases'>,
): ResponsiveColumn<SlowRow>[] {
  return [
    {
      id: 'timestamp',
      header: (
        <SortHeader
          field="timestamp"
          label={t('slowQueries.timestamp')}
          sortField={sortField}
          sortDir={sortDir}
          onToggle={onToggle}
        />
      ),
      cardLabel: t('slowQueries.timestamp'),
      cell: ({ entry }) => (
        <span className="text-xs text-muted-foreground">
          {formatDateTime(new Date(entry.timestamp))}
        </span>
      ),
    },
    {
      id: 'duration',
      header: (
        <SortHeader
          field="duration_ms"
          label={t('slowQueries.duration')}
          sortField={sortField}
          sortDir={sortDir}
          onToggle={onToggle}
        />
      ),
      cardLabel: t('slowQueries.duration'),
      cell: ({ entry }) => (
        <span
          className={
            entry.duration_ms >= 1000
              ? 'font-medium text-destructive'
              : 'font-medium text-foreground'
          }
        >
          {t('slowQueries.durationValue', {
            value: formatNumber(entry.duration_ms, {
              maximumFractionDigits: 2,
            }),
          })}
        </span>
      ),
    },
    {
      id: 'rows',
      header: t('slowQueries.rowsExamined'),
      priority: 2,
      cell: ({ entry }) => (
        <span className="text-xs text-muted-foreground">
          {entry.rows_examined !== undefined
            ? formatNumber(entry.rows_examined)
            : '-'}
        </span>
      ),
    },
    {
      id: 'query',
      header: t('slowQueries.query'),
      primary: true,
      cell: ({ entry }) => (
        <div className="space-y-1">
          <span
            className="block font-mono text-xs break-words whitespace-pre-wrap"
            title={entry.query}
          >
            {entry.query.length > MAX_QUERY_PREVIEW_CHARS
              ? entry.query.slice(0, MAX_QUERY_PREVIEW_CHARS) + '...'
              : entry.query}
          </span>
          <Link
            to="/databases/$name/console"
            params={{ name: databaseName }}
            search={{ sql: entry.query }}
            className="text-xs text-primary underline-offset-4 hover:underline"
          >
            {t('slowQueries.openInConsole')}
          </Link>
        </div>
      ),
    },
  ]
}
