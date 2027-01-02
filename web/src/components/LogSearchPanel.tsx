import { LoadError } from '@/components/LoadError'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import type { LogEntry } from '../types/logs'
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  BellRingGlassIcon,
  CheckGlassIcon,
  DownloadGlassIcon,
  LinkGlassIcon,
  RestoreGlassIcon,
  SearchGlassIcon,
  SortAzGlassIcon,
} from '@thesvg/ui-react'
import { ListGlassIcon } from '@thesvg/ui-react'
import { LogFilterBar } from './LogFilterBar'
import { Button } from './ui/button'
import {
  buildLogQuery,
  formatFieldFilter,
  parseFieldFilters,
} from '../lib/logFilters'
import { EMPTY_FILTERS } from '../lib/deploymentFilters'
import { deploymentKeys, fetchDeploymentPage } from '../queries/deployments'
import type { LogsSearch } from '../lib/observabilitySearch'
import { logDownloadURL, useLogSearch } from '../queries/logs'
import { buttonVariants } from './ui/button'
import { LogSearchInput } from './LogSearchInput'
import { LogSearchEmptyState } from './LogSearchEmptyState'
import { LogSearchRows } from './LogSearchRows'
import { SavedLogQueriesMenu } from './SavedLogQueriesMenu'
import { CreateLogAlertDialog } from './CreateLogAlertDialog'
import { LogEntryDetail } from './LogEntryDetail'
import { useLogShortcuts } from '../hooks/useLogShortcuts'
import {
  rangeSeconds,
  rememberQuery,
  type RecentQuery,
} from '../lib/logExplorer'
import type { LogQuerySpec } from '../types/logExplorer'
import { LogLevelChips } from './LogLevelChips'
import {
  countLevels,
  filterByLevels,
  summarizeShown,
  toggleLevel,
  type LevelBucket,
} from '../lib/logLevels'
import { Skeleton } from './ui/skeleton'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
  type TimeRangeKey,
} from '../lib/timeRange'
import { TimeRangeControls } from './TimeRangeControls'
import { CustomRangePicker } from './CustomRangePicker'

// Historical log search over GET /api/v1/apps/{name}/logs
// (internal/api/logs.go): a full-text query over entries
// telemetry has already stored, distinct from the live SSE tail this
// panel now sits alongside as the "Search" tab in
// routes/apps/$name/logs.tsx (components/LiveLogViewer.tsx renders the
// "Live" tab, following the running container's own output as it
// streams). This panel searches a time range of already-persisted log
// entries after the fact, answering "why was this app slow at 3am last
// Tuesday" without leaving the dashboard, so it is a request/response
// query through TanStack Query, not a kept-open EventSource. It shares
// LiveLogViewer's visual language (monospace rows, stderr highlighted,
// TanStack Virtual) because that's still the right look for a log line,
// not because it shares any code path with it.

// Relative range keys a saved query can reproduce.
const TIME_RANGE_KEYS: TimeRangeKey[] = ['15m', '1h', '6h', '24h', '7d', '30d']
const SEARCH_DEBOUNCE_MS = 300
// Newest entries fetched per search; the response total says how many matched.
const LOG_SEARCH_LIMIT = 1000

// Log-line-shaped placeholder for the search's own in-flight window,
// varying bar widths so it reads as text rather than a generic block,
// matching the dark monospace panel the real rows render into below.
const SKELETON_ROW_WIDTHS = ['w-3/4', 'w-1/2', 'w-5/6', 'w-2/3', 'w-1/3']

function LogSearchSkeleton() {
  return (
    <div
      className="space-y-1.5 rounded-lg border border-glinr-code-border bg-glinr-code-bg p-3"
      aria-hidden="true"
    >
      {SKELETON_ROW_WIDTHS.map((width, i) => (
        <Skeleton
          key={i}
          className={`h-3 ${width} bg-glinr-code-line-highlight`}
        />
      ))}
    </div>
  )
}

// With `onSearchChange` the filters live in the URL (route search params);
// without it the panel keeps them in local state.
export function LogSearchPanel({
  appName,
  search: searchProp,
  onSearchChange,
}: {
  appName: string
  search?: LogsSearch
  onSearchChange?: (next: LogsSearch) => void
}) {
  const { t } = useTranslation('observability')
  const { t: tl } = useTranslation('buildLogs', { keyPrefix: 'logSearch' })
  const [localSearch, setLocalSearch] = useState<LogsSearch>({})
  const filters = onSearchChange ? (searchProp ?? {}) : localSearch
  const update = (patch: Partial<LogsSearch>) => {
    const next = { ...filters, ...patch }
    if (onSearchChange) {
      onSearchChange(next)
    } else {
      setLocalSearch(next)
    }
  }

  // A draft belongs to the URL query it started from. Back/forward and
  // saved searches must take precedence over a pending debounce.
  const [draft, setDraft] = useState<{
    base: string | undefined
    text: string
  } | null>(null)
  if (draft && draft.base !== filters.q) setDraft(null)
  const activeDraft = draft && draft.base === filters.q ? draft : null
  const query = activeDraft?.text ?? filters.q ?? ''
  const setQuery = (text: string) => setDraft({ base: filters.q, text })
  const debouncedQuery = (filters.q ?? '').trim()
  const [rangeKey, setRangeKeyState] = useState<TimeRangeKey>(
    DEFAULT_TIME_RANGE_KEY,
  )
  const [refreshNonce, setRefreshNonce] = useState(0)
  // First search stays on the last hour; all time is an explicit opt in.
  const [allTime, setAllTime] = useState(false)
  const [sinceDeploy, setSinceDeploy] = useState(false)
  const lastDeploy = useQuery({
    queryKey: [...deploymentKeys.all, 'last-ready', appName],
    queryFn: ({ signal }) =>
      fetchDeploymentPage(
        { ...EMPTY_FILTERS, status: ['ready'], app: appName },
        '',
        '',
        signal,
      ),
    retry: false,
  })
  const started = lastDeploy.data?.items?.[0]?.started_at
  const deployStart =
    started && Number.isFinite(Date.parse(started)) ? started : undefined
  const activeDeploy = sinceDeploy ? deployStart : undefined
  const [levels, setLevels] = useState<ReadonlySet<LevelBucket>>(new Set())
  const { copied, copy } = useCopyToClipboard()
  const [wrap, setWrap] = useState(false)
  // Off by default; the stored lines are never changed, only the view.
  const [collapse, setCollapse] = useState(false)
  const [selection, setSelection] = useState<LogEntry | null>(null)
  const [alertOpen, setAlertOpen] = useState(false)
  const searchInputRef = useRef<HTMLInputElement>(null)

  const trimmedQuery = debouncedQuery
  const actionQuery = query.trim() || undefined
  const commitQuery = useEffectEvent((text: string) => {
    const q = text.trim() || undefined
    if (q !== filters.q) update({ q })
  })
  useEffect(() => {
    if (!activeDraft) return
    const timer = setTimeout(
      () => commitQuery(activeDraft.text),
      SEARCH_DEBOUNCE_MS,
    )
    return () => clearTimeout(timer)
  }, [activeDraft])

  const fixed = Boolean(
    filters.from &&
    filters.to &&
    Date.parse(filters.from) < Date.parse(filters.to),
  )
  const fixedFrom = fixed ? filters.from : undefined
  const fixedTo = fixed ? filters.to : undefined
  const setRangeKey = (key: TimeRangeKey) => {
    setRangeKeyState(key)
    setAllTime(false)
    setSinceDeploy(false)
    if (filters.from || filters.to) {
      update({ from: undefined, to: undefined })
    }
  }

  const range = useMemo(
    () =>
      fixedFrom && fixedTo
        ? { from: new Date(fixedFrom), to: new Date(fixedTo) }
        : activeDeploy
          ? { from: new Date(activeDeploy), to: new Date() }
          : allTime
            ? { from: new Date(0), to: new Date() }
            : resolveTimeRange(rangeKey),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rangeKey, refreshNonce, fixedFrom, fixedTo, allTime, activeDeploy],
  )
  const fieldFilters = useMemo(
    () => parseFieldFilters(filters.field ?? []),
    [filters.field],
  )
  const queryState = {
    from: range.from,
    to: range.to,
    q: trimmedQuery || undefined,
    level: filters.level,
    container: filters.container,
    stream: filters.stream,
    fields: fieldFilters,
    signature: filters.signature,
    order: trimmedQuery ? filters.order : undefined,
    collapse,
  }

  const { data, isLoading, error, refetch } = useLogSearch(appName, {
    ...queryState,
    limit: LOG_SEARCH_LIMIT,
  })

  const actionState = {
    ...queryState,
    q: actionQuery,
    order: actionQuery ? filters.order : undefined,
  }
  const copyPermalink = () => {
    const params = buildLogQuery(actionState)
    params.set('tab', 'search')
    copy(
      `${window.location.origin}${window.location.pathname}?${params.toString()}`,
    )
  }
  const loaded = useMemo(() => data?.entries ?? [], [data])
  const counts = useMemo(() => countLevels(loaded), [loaded])
  const entries = useMemo(
    () => filterByLevels(loaded, levels),
    [loaded, levels],
  )
  const clearFilters = () => {
    setDraft(null)
    setLevels(new Set())
    setSelection(null)
    setSinceDeploy(false)
    if (!allTime) setRangeKeyState('30d')
    update({
      q: undefined,
      level: undefined,
      container: undefined,
      stream: undefined,
      field: undefined,
      signature: undefined,
      order: undefined,
      from: undefined,
      to: undefined,
    })
    searchInputRef.current?.focus()
  }
  const current: RecentQuery = {
    q: trimmedQuery || undefined,
    level: filters.level,
    field: filters.field,
  }
  const currentSpec: LogQuerySpec = {
    q: current.q,
    level: filters.level,
    stream: filters.stream,
    fields: filters.field,
    container: filters.container,
    ...(fixed || activeDeploy || allTime
      ? { from: range.from.toISOString(), to: range.to.toISOString() }
      : { range: rangeKey }),
  }
  useEffect(() => {
    if (data) {
      rememberQuery(appName, current)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data])
  const applySpec = (spec: LogQuerySpec) => {
    const secs = rangeSeconds(spec.range)
    const key = TIME_RANGE_KEYS.find((k) => rangeSeconds(k) === secs)
    if (key) {
      setRangeKeyState(key)
    }
    setSinceDeploy(false)
    setAllTime(false)
    setLevels(new Set())
    setSelection(null)
    setDraft(null)
    update({
      q: spec.q,
      order: undefined,
      level: spec.level,
      stream: spec.stream,
      container: spec.container,
      field: spec.fields?.length ? spec.fields : undefined,
      signature: undefined,
      from: spec.from,
      to: spec.to,
    })
  }
  const addFieldFilter = (path: string, value: string) => {
    const next = `${path}=${value}`
    if (!(filters.field ?? []).includes(next)) {
      update({ field: [...(filters.field ?? []), next] })
    }
  }
  const index = selection ? entries.indexOf(selection) : -1
  const selected = index < 0 ? null : index
  const setSelected = (next: number | null) =>
    setSelection(next === null ? null : (entries[next] ?? null))
  useLogShortcuts({
    focusSearch: () => searchInputRef.current?.focus(),
    toggleWrap: () => {
      setWrap((w) => !w)
    },
    next: () => {
      setSelected(Math.min(entries.length - 1, (selected ?? -1) + 1))
    },
    previous: () => {
      setSelected(Math.max(0, (selected ?? 1) - 1))
    },
    close: () => {
      setSelected(null)
    },
  })

  const selectedEntry = selected === null ? undefined : entries[selected]

  return (
    // id is a scroll-to-anchor target for AlertRulesPanel's "View logs"
    // link on a crashlooping rule: the last-200-lines-that-fired payload
    // only ever reaches the configured notify_url (see AlertRulesPanel's
    // header comment), so the honest thing this dashboard can offer
    // instead is jumping straight to this app's own live/historical log
    // view, not fabricating a view of lines this API cannot return.
    <section
      id="log-search"
      className="min-w-0 rounded-lg border border-border p-3 sm:p-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <SearchGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('databaseLogs.title')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('databaseLogs.description')}
          </p>
        </div>
        <TimeRangeControls
          rangeKey={
            allTime || sinceDeploy || (fixedFrom && fixedTo)
              ? 'custom'
              : rangeKey
          }
          onRangeChange={setRangeKey}
          onRefresh={() => {
            if (fixed) void refetch()
            else setRefreshNonce((n) => n + 1)
          }}
        >
          {allTime ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                setRangeKey(DEFAULT_TIME_RANGE_KEY)
              }}
            >
              {tl('backToHour')}
            </Button>
          ) : (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={Boolean(fixedFrom || fixedTo)}
              onClick={() => {
                setAllTime(true)
                setSinceDeploy(false)
              }}
            >
              {tl('allTime')}
            </Button>
          )}
          {deployStart ? (
            <Button
              type="button"
              variant={sinceDeploy ? 'secondary' : 'outline'}
              size="sm"
              aria-pressed={sinceDeploy}
              onClick={() => {
                setRangeKey(DEFAULT_TIME_RANGE_KEY)
                setSinceDeploy(true)
              }}
            >
              {tl('sinceDeploy')}
            </Button>
          ) : null}
          <SavedLogQueriesMenu
            appName={appName}
            current={{ ...current, q: actionQuery }}
            currentSpec={{ ...currentSpec, q: actionQuery }}
            onApply={applySpec}
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              setAlertOpen(true)
            }}
          >
            <BellRingGlassIcon className="size-5" aria-hidden="true" />
            {t('explorer.alertFromSearch')}
          </Button>
          <Button
            type="button"
            variant={wrap ? 'secondary' : 'outline'}
            size="sm"
            aria-pressed={wrap}
            onClick={() => {
              setWrap((w) => !w)
            }}
          >
            <ListGlassIcon className="size-5.5" aria-hidden="true" />
            {t('explorer.wrap')}
          </Button>
          <Button
            type="button"
            variant={collapse ? 'secondary' : 'outline'}
            size="sm"
            aria-pressed={collapse}
            title={t('explorer.collapseHint')}
            onClick={() => {
              setCollapse((c) => !c)
            }}
          >
            <ListGlassIcon className="size-5.5" aria-hidden="true" />
            {t('explorer.collapse')}
          </Button>
          <a
            href={logDownloadURL(appName, actionState)}
            download
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            <DownloadGlassIcon className="size-5" aria-hidden="true" />
            {t('databaseLogs.download')}
          </a>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={copyPermalink}
          >
            {copied ? (
              <CheckGlassIcon className="size-5" aria-hidden="true" />
            ) : (
              <LinkGlassIcon className="size-5" aria-hidden="true" />
            )}
            {copied ? t('logs.copied') : t('logs.copyPermalink')}
          </Button>
        </TimeRangeControls>
      </div>

      <div className="mt-3">
        <CustomRangePicker
          key={`${range.from.getTime()}-${range.to.getTime()}`}
          from={range.from}
          to={range.to}
          onApply={(from, to) => {
            setAllTime(false)
            setSinceDeploy(false)
            update({ from: from.toISOString(), to: to.toISOString() })
          }}
        />
      </div>

      {lastDeploy.error ? (
        <p role="alert" className="mt-2 text-xs text-destructive">
          {tl('deploysFailed', { error: lastDeploy.error.message })}
        </p>
      ) : null}

      <LogSearchInput
        inputRef={searchInputRef}
        query={query}
        setQuery={setQuery}
        placeholder={t('explorer.searchPlaceholder')}
        label={t('explorer.searchLabel')}
        clearLabel={t('explorer.clearSearch')}
        describedBy="log-search-syntax"
      />
      <div className="mt-1 flex flex-wrap items-center justify-between gap-2">
        <p id="log-search-syntax" className="text-xs text-muted-foreground">
          {t('explorer.searchSyntax')}
        </p>
        {trimmedQuery ? (
          <div
            role="group"
            aria-label={t('explorer.orderLabel')}
            className="flex items-center gap-1"
          >
            {(['newest', 'relevance'] as const).map((mode) => {
              const active = (filters.order ?? 'newest') === mode
              return (
                <Button
                  key={mode}
                  type="button"
                  size="sm"
                  variant={active ? 'secondary' : 'outline'}
                  aria-pressed={active}
                  onClick={() => {
                    update({ order: mode === 'relevance' ? mode : undefined })
                  }}
                >
                  {mode === 'relevance' ? (
                    <SortAzGlassIcon className="size-5" aria-hidden="true" />
                  ) : (
                    <RestoreGlassIcon className="size-5" aria-hidden="true" />
                  )}
                  {mode === 'relevance'
                    ? t('explorer.orderRelevance')
                    : t('explorer.orderNewest')}
                </Button>
              )
            })}
          </div>
        ) : null}
      </div>

      {filters.signature ? (
        <p className="mt-2 flex items-center gap-2 text-xs text-muted-foreground">
          {t('explorer.signatureFilter', { id: filters.signature })}
          <button
            type="button"
            className="underline"
            onClick={() => {
              update({ signature: undefined })
            }}
          >
            {t('explorer.clearSignature')}
          </button>
        </p>
      ) : null}

      <LogFilterBar
        containers={data?.containers ?? []}
        container={filters.container}
        stream={filters.stream}
        level={filters.level}
        fields={fieldFilters}
        onContainer={(container) => {
          update({ container })
        }}
        onStream={(stream) => {
          update({ stream })
        }}
        onLevel={(level) => {
          update({ level })
        }}
        onFields={(next) => {
          update({
            field: next.length > 0 ? next.map(formatFieldFilter) : undefined,
          })
        }}
      />

      <div className="mt-3" aria-busy={isLoading}>
        {isLoading ? (
          <LogSearchSkeleton />
        ) : error ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : loaded.length === 0 ? (
          <LogSearchEmptyState
            resourceKind="app"
            search={{
              query: trimmedQuery,
              rangeKey:
                fixed || activeDeploy ? 'custom' : allTime ? 'all' : rangeKey,
              filtered: Boolean(
                filters.level ||
                filters.stream ||
                filters.container ||
                filters.signature ||
                filters.field?.length ||
                levels.size,
              ),
              clear: clearFilters,
            }}
          />
        ) : (
          <>
            <div className="mb-2 space-y-1.5">
              <LogLevelChips
                counts={counts}
                selected={levels}
                onToggle={(bucket) => {
                  setLevels((prev) => toggleLevel(prev, bucket))
                }}
              />
              <p
                role="status"
                className="px-1 text-xs wrap-anywhere text-muted-foreground"
              >
                {summarizeShown(
                  entries.length,
                  loaded.length,
                  data?.total ?? loaded.length,
                  levels.size > 0,
                )}
                {debouncedQuery
                  ? ` ${t('logs.matching', { query: debouncedQuery })}`
                  : ''}
              </p>
            </div>
            {entries.length === 0 ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setLevels(new Set())}
              >
                {t('logSearchEmpty.clear')}
              </Button>
            ) : (
              <LogSearchRows
                entries={entries}
                showContainer={(data?.containers.length ?? 0) > 1}
                wrap={wrap}
                selected={selected}
                onSelect={setSelected}
              />
            )}
            {selectedEntry ? (
              <LogEntryDetail
                appName={appName}
                entry={selectedEntry}
                onAddFilter={addFieldFilter}
                onClose={() => {
                  setSelected(null)
                }}
              />
            ) : null}
          </>
        )}
      </div>
      {alertOpen ? (
        <CreateLogAlertDialog
          appName={appName}
          open={alertOpen}
          onOpenChange={setAlertOpen}
          defaults={{
            name: t('explorer.alertDefaultName', { app: appName }),
            query: actionQuery,
            level: filters.level,
            fields: filters.field,
          }}
        />
      ) : null}
    </section>
  )
}
