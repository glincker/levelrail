import { logTone, type LogTone } from '../lib/logTone'
import { useMemo, useRef, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  DownloadGlassIcon,
  ListGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { useDatabaseLogSearch } from '../queries/databaseLogs'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { databaseLogDownloadURL } from '../queries/logs'
import { Button, buttonVariants } from './ui/button'
import { LogSearchInput } from './LogSearchInput'
import { LogSearchEmptyState } from './LogSearchEmptyState'
import { Skeleton } from './ui/skeleton'
import { stripAnsi } from '../lib/stripAnsi'
import { TruncatedText } from './ui/TruncatedText'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
  type TimeRangeKey,
} from '../lib/timeRange'
import type { DatabaseLogsSearch } from '../lib/observabilitySearch'
import { TimeRangeControls } from './TimeRangeControls'
import { CustomRangePicker } from './CustomRangePicker'
import { formatNumber, formatTime } from '@/lib/formatDate'

// Historical log search over GET /api/v1/databases/{name}/logs
// (internal/api/database_logs.go): the database-kind counterpart to
// LogSearchPanel.tsx. Same virtualized monospace row rendering and
// structured-field formatting, same time-range presets; only the query
// hook and endpoint differ.

const ROW_HEIGHT_PX = 22
const TONE_CLASS: Record<LogTone, string> = {
  error: 'text-glinr-code-log-error',
  warning: 'text-glinr-code-log-warn',
  system: 'text-glinr-code-muted italic',
  normal: 'text-glinr-code-fg',
}
const SEARCH_DEBOUNCE_MS = 300

// Log-line-shaped placeholder for the search's own in-flight window,
// mirroring LogSearchPanel.tsx's own skeleton exactly (see this file's
// header comment on why the two panels stay parallel duplicates).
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

export function DatabaseLogSearchPanel({
  databaseName,
  search: urlSearch,
  onSearchChange,
}: {
  databaseName: string
  search: DatabaseLogsSearch
  onSearchChange: (patch: DatabaseLogsSearch) => void
}) {
  const searchInputRef = useRef<HTMLInputElement>(null)
  const [wrap, setWrap] = useState(false)
  const query = urlSearch.q ?? ''
  const setQuery = (value: string) => {
    onSearchChange({ q: value || undefined })
  }
  const debouncedQuery = useDebouncedValue(query, SEARCH_DEBOUNCE_MS)
  const rangeKey = urlSearch.range ?? DEFAULT_TIME_RANGE_KEY
  const setRangeKey = (range: TimeRangeKey) => {
    onSearchChange({ range, from: undefined, to: undefined })
  }
  const { from: fixedFrom, to: fixedTo } = urlSearch
  const [refreshNonce, setRefreshNonce] = useState(0)

  const range = useMemo(
    () =>
      fixedFrom && fixedTo
        ? { from: new Date(fixedFrom), to: new Date(fixedTo) }
        : resolveTimeRange(rangeKey),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rangeKey, refreshNonce, fixedFrom, fixedTo],
  )

  const { data, isLoading, error, refetch } = useDatabaseLogSearch(
    databaseName,
    {
      from: range.from,
      to: range.to,
      q: debouncedQuery.trim() || undefined,
    },
  )
  const { t: tInbox } = useTranslation('inbox')
  const entries = data ?? []
  const { t } = useTranslation('observability')
  const search = {
    query: debouncedQuery.trim(),
    rangeKey,
    clear: () => {
      onSearchChange({ q: undefined, range: '30d' })
      searchInputRef.current?.focus()
    },
  }

  const [scrollEl, setScrollEl] = useState<HTMLDivElement | null>(null)

  const virtualizer = useVirtualizer({
    count: entries.length,
    getScrollElement: () => scrollEl,
    estimateSize: () => ROW_HEIGHT_PX,
    overscan: 20,
  })

  return (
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
          rangeKey={fixedFrom && fixedTo ? 'custom' : rangeKey}
          onRangeChange={setRangeKey}
          onRefresh={() => {
            setRefreshNonce((n) => n + 1)
          }}
        >
          <Button
            type="button"
            size="sm"
            variant={wrap ? 'secondary' : 'outline'}
            aria-pressed={wrap}
            onClick={() => setWrap((w) => !w)}
          >
            <ListGlassIcon aria-hidden="true" className="size-5" />
            {t('explorer.wrap')}
          </Button>
          <a
            href={databaseLogDownloadURL(databaseName, {
              from: range.from,
              to: range.to,
              q: query.trim() || undefined,
            })}
            download
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            <DownloadGlassIcon className="size-5" aria-hidden="true" />
            {t('databaseLogs.download')}
          </a>
        </TimeRangeControls>
      </div>

      <div className="mt-3">
        <CustomRangePicker
          key={`${range.from.getTime()}-${range.to.getTime()}`}
          from={range.from}
          to={range.to}
          onApply={(from, to) => {
            onSearchChange({
              from: from.toISOString(),
              to: to.toISOString(),
            })
          }}
        />
      </div>

      <LogSearchInput
        inputRef={searchInputRef}
        query={query}
        setQuery={setQuery}
        placeholder={t('databaseLogs.searchPlaceholder')}
        label={t('databaseLogs.searchLabel')}
        clearLabel={t('databaseLogs.clearSearch')}
      />

      <div className="mt-3" aria-busy={isLoading}>
        {isLoading ? (
          <LogSearchSkeleton />
        ) : error ? (
          <div
            role="alert"
            className="flex flex-wrap items-center gap-3 px-1 py-2"
          >
            <p className="text-sm wrap-anywhere text-destructive">
              {error.message}
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void refetch()}
            >
              {tInbox('retry')}
            </Button>
          </div>
        ) : entries.length === 0 ? (
          <LogSearchEmptyState resourceKind="database" search={search} />
        ) : (
          <>
            <p
              role="status"
              className="mb-1.5 px-1 text-xs wrap-anywhere text-muted-foreground"
            >
              {debouncedQuery.trim()
                ? t('databaseLogs.matching', {
                    total: formatNumber(entries.length),
                    query: debouncedQuery.trim(),
                  })
                : t('databaseLogs.entries', {
                    total: formatNumber(entries.length),
                  })}
            </p>
            <div
              ref={setScrollEl}
              role="region"
              aria-label={t('databaseLogs.title')}
              tabIndex={0}
              className="h-[50vh] overflow-auto rounded-lg border border-glinr-code-border bg-glinr-code-bg font-mono text-xs leading-5 text-glinr-code-fg focus-visible:ring-2 focus-visible:ring-ring"
            >
              <div
                style={{
                  height: virtualizer.getTotalSize(),
                  position: 'relative',
                }}
              >
                {virtualizer.getVirtualItems().map((virtualRow) => {
                  const entry = entries[virtualRow.index]
                  if (!entry) {
                    return null
                  }
                  const text = stripAnsi(
                    entry.structured
                      ? formatStructuredFields(entry.fields, entry.message)
                      : entry.message,
                  )
                  const tone = logTone(entry.stream, text)
                  return (
                    <div
                      key={virtualRow.key}
                      data-index={virtualRow.index}
                      ref={virtualizer.measureElement}
                      style={{
                        position: 'absolute',
                        top: 0,
                        left: 0,
                        width: '100%',
                        height: wrap ? undefined : ROW_HEIGHT_PX,
                        transform: `translateY(${virtualRow.start}px)`,
                      }}
                      className="flex min-w-0 items-baseline gap-2 px-3 py-px"
                    >
                      <span className="shrink-0 text-glinr-code-log-timestamp tabular-nums">
                        {formatTime(new Date(entry.timestamp))}
                      </span>
                      <span
                        className={`shrink-0 rounded px-1 text-[0.65rem] uppercase ${
                          tone === 'error'
                            ? 'bg-glinr-code-log-error-bg text-glinr-code-log-error'
                            : 'bg-glinr-code-line-highlight text-glinr-code-muted'
                        }`}
                      >
                        {entry.stream}
                      </span>
                      {entry.structured ? (
                        <span className="shrink-0 rounded bg-tone-info-soft px-1 text-[0.65rem] uppercase text-tone-info">
                          json
                        </span>
                      ) : null}
                      {wrap ? (
                        <span
                          className={`min-w-0 flex-1 wrap-anywhere whitespace-pre-wrap ${TONE_CLASS[tone]}`}
                        >
                          {text}
                        </span>
                      ) : (
                        <TruncatedText
                          text={text}
                          className={`whitespace-pre focus-visible:ring-inset ${TONE_CLASS[tone]}`}
                        />
                      )}
                    </div>
                  )
                })}
              </div>
            </div>
          </>
        )}
      </div>
    </section>
  )
}

function formatStructuredFields(
  fields: Record<string, unknown> | undefined,
  fallbackMessage: string,
): string {
  if (!fields || Object.keys(fields).length === 0) {
    return fallbackMessage
  }
  return Object.entries(fields)
    .map(([key, value]) => `${key}=${stringifyFieldValue(value)}`)
    .join(' ')
}

function stringifyFieldValue(value: unknown): string {
  if (typeof value === 'string') {
    return value
  }
  return JSON.stringify(value)
}
