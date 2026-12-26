import { useMemo, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
  type TimeRangeKey,
} from '../../lib/timeRange'
import { useModelLogSearch } from '../../queries/modelLogs'
import { LogTerminal } from '../LogTerminal'
import { TimeRangeControls } from '../TimeRangeControls'

const SEARCH_DEBOUNCE_MS = 300
const noop = () => {}

// Lines from before the live stream connected, searched on the server.
export function ModelLogSearch({ modelName }: { modelName: string }) {
  const t = useUntypedNamespaceT('observability')
  const [query, setQuery] = useState('')
  const [rangeKey, setRangeKey] = useState<TimeRangeKey>(DEFAULT_TIME_RANGE_KEY)
  const [refreshNonce, setRefreshNonce] = useState(0)
  const q = useDebouncedValue(query, SEARCH_DEBOUNCE_MS).trim()
  const range = useMemo(
    () => resolveTimeRange(rangeKey),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rangeKey, refreshNonce],
  )
  const { data, isPending, error } = useModelLogSearch(modelName, {
    from: range.from,
    to: range.to,
    q,
  })
  const lines = useMemo(
    () =>
      (data?.entries ?? []).map((e, id) => ({
        id,
        line: e.message,
        stream: e.stream,
        at: Date.parse(e.timestamp),
      })),
    [data],
  )
  const total = data?.total ?? lines.length

  return (
    <section aria-label={t('modelLogs.title')} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="text-sm font-semibold">{t('modelLogs.title')}</h3>
        <TimeRangeControls
          rangeKey={rangeKey}
          onRangeChange={setRangeKey}
          onRefresh={() => {
            setRefreshNonce((n) => n + 1)
          }}
        />
      </div>
      <Input
        type="search"
        value={query}
        aria-label={t('modelLogs.searchLabel')}
        placeholder={t('modelLogs.placeholder')}
        className="font-mono"
        onChange={(e) => {
          setQuery(e.target.value)
        }}
      />
      {isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : lines.length === 0 ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('modelLogs.empty')}
        </p>
      ) : (
        <>
          {total > lines.length ? (
            <p className="text-xs text-muted-foreground">
              {t('modelLogs.trimmed', { shown: lines.length, total })}
            </p>
          ) : null}
          <LogTerminal
            resourceName={modelName}
            lines={lines}
            isPaused={false}
            pause={noop}
            resume={noop}
            isFinished
            heightClassName="h-[50vh]"
          />
        </>
      )}
    </section>
  )
}

// ref: 223d6bd37add
