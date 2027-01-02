import { lazy, Suspense, useState } from 'react'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { Card } from '../ui/card'
import { PageHeader } from '../shell/PageHeader'
import { Input } from '../ui/input'
import { NativeSelect } from '../ui/native-select'
import { EmptyState } from '../ui/empty-state'
import { LoadError } from '../LoadError'
import {
  useAllLogSearch,
  type AllLogSearchParams,
} from '../../queries/logSearchAll'
import {
  useDeleteLogQuery,
  useSaveLogQuery,
  useSavedLogQueries,
} from '../../queries/logExplorer'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '@/lib/formatDate'
import { SearchResultActions } from './SearchResultActions'
import { ScopedAlerts } from './ScopedAlerts'
import { LogVolumeChart } from './LogVolumeChart'
import { LogsAroundLink } from '../LogsAroundLink'
import { SavedRemoveConfirm, type SavedItem } from '../SavedRemoveConfirm'

const RANGE_KEYS = ['15m', '1h', '6h', '24h', '7d'] as const
type RangeKey = (typeof RANGE_KEYS)[number]
const RANGES: Record<RangeKey, number> = {
  '15m': 15 * 60_000,
  '1h': 60 * 60_000,
  '6h': 6 * 60 * 60_000,
  '24h': 24 * 60 * 60_000,
  '7d': 7 * 24 * 60 * 60_000,
}
const SOURCE_KEYS = ['app', 'node', 'hub', 'syslog'] as const
const LEVELS = ['', 'debug', 'info', 'warn', 'error', 'fatal']

const LiveTailPanel = lazy(() => import('./LiveTailPanel'))
const AccessLogSearchPanel = lazy(
  () => import('../accessLog/AccessLogSearchPanel'),
)
const MODES = ['search', 'requests', 'live'] as const
type Mode = (typeof MODES)[number]
const PANEL_FALLBACK = (
  <div className="h-64 animate-pulse rounded-lg bg-muted motion-reduce:animate-none" />
)

function searchParams(
  q: string,
  level: string,
  range: RangeKey,
  source: string,
): AllLogSearchParams {
  const now = Date.now()
  return {
    q,
    level,
    sources: [source],
    fromIso: new Date(now - RANGES[range]).toISOString(),
    toIso: new Date(now).toISOString(),
  }
}

export function LogSearchAllPage() {
  const tLive = useUntypedNamespaceT('liveTail')
  const t = useUntypedNamespaceT('logSearchAll')
  // Shareable state: the query string seeds the form and follows each search.
  const initial = new URLSearchParams(window.location.search)
  const [mode, setMode] = useState<Mode>(
    MODES.find((m) => m === initial.get('mode')) ?? 'search',
  )
  const [q, setQ] = useState(initial.get('q') ?? '')
  const [level, setLevel] = useState(initial.get('level') ?? '')
  const [range, setRange] = useState<RangeKey>(
    RANGE_KEYS.find((k) => k === initial.get('range')) ?? '1h',
  )
  const [source, setSource] = useState(
    SOURCE_KEYS.find((k) => k === initial.get('source')) ?? 'app',
  )
  const [name, setName] = useState('')
  // A link that names a query, level or window opens with its results.
  const [submitted, setSubmitted] = useState<AllLogSearchParams | null>(() => {
    const fromIso = initial.get('from')
    const toIso = initial.get('to')
    if (fromIso && toIso) {
      return { q, level, sources: [source], fromIso, toIso }
    }
    return initial.get('q') || initial.get('level')
      ? searchParams(q, level, range, source)
      : null
  })
  const result = useAllLogSearch(submitted)
  const saved = useSavedLogQueries('')
  const save = useSaveLogQuery('')
  const del = useDeleteLogQuery('')
  const [doomed, setDoomed] = useState<SavedItem | null>(null)

  const run = (nq = q, nl = level, nr = range, ns = source) => {
    const next = new URLSearchParams({
      q: nq,
      level: nl,
      range: nr,
      source: ns,
    })
    window.history.replaceState(null, '', `?${next.toString()}`)
    setSubmitted(searchParams(nq, nl, nr, ns))
  }
  const zoom = (fromIso: string, toIso: string) => {
    if (!submitted) return
    const next = new URLSearchParams({
      q: submitted.q,
      level: submitted.level,
      source: submitted.sources[0] ?? 'app',
      from: fromIso,
      to: toIso,
    })
    window.history.replaceState(null, '', `?${next.toString()}`)
    setSubmitted({ ...submitted, fromIso, toIso })
  }
  const global = (saved.data ?? []).filter((s) => !s.app)

  return (
    <div className="flex flex-col gap-4 p-6">
      <PageHeader title={t('title')} />
      <div className="flex gap-1" role="group" aria-label={tLive('mode')}>
        {MODES.map((m) => (
          <Button
            key={m}
            type="button"
            size="sm"
            variant={mode === m ? 'default' : 'outline'}
            aria-pressed={mode === m}
            onClick={() => {
              window.history.replaceState(
                null,
                '',
                m === 'search' ? window.location.pathname : `?mode=${m}`,
              )
              setMode(m)
            }}
          >
            {m === 'requests' ? t('requestsTab') : tLive(`modes.${m}`)}
          </Button>
        ))}
      </div>
      {mode === 'live' ? (
        <Suspense fallback={PANEL_FALLBACK}>
          <LiveTailPanel />
        </Suspense>
      ) : mode === 'requests' ? (
        <Suspense fallback={PANEL_FALLBACK}>
          <AccessLogSearchPanel />
        </Suspense>
      ) : (
        <Card className="gap-0 pb-0">
          <form
            className="flex flex-wrap items-center gap-2 border-b border-border/50 px-(--card-spacing) py-2"
            onSubmit={(e) => {
              e.preventDefault()
              run()
            }}
          >
            <Input
              className="max-w-md"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder={t('queryPlaceholder')}
              aria-label={t('queryLabel')}
            />
            <NativeSelect
              value={level}
              onChange={(e) => setLevel(e.target.value)}
              aria-label={t('levelLabel')}
            >
              {LEVELS.map((l) => (
                <option key={l} value={l}>
                  {l === '' ? t('anyLevel') : l}
                </option>
              ))}
            </NativeSelect>
            <NativeSelect
              value={source}
              onChange={(e) =>
                setSource(
                  SOURCE_KEYS.find((k) => k === e.target.value) ?? 'app',
                )
              }
              aria-label={t('sourceLabel')}
            >
              {SOURCE_KEYS.map((k) => (
                <option key={k} value={k}>
                  {t(`source.${k}`)}
                </option>
              ))}
            </NativeSelect>
            <NativeSelect
              value={range}
              onChange={(e) => setRange(e.target.value as RangeKey)}
              aria-label={t('rangeLabel')}
            >
              {RANGE_KEYS.map((r) => (
                <option key={r} value={r}>
                  {t(`range.${r}`)}
                </option>
              ))}
            </NativeSelect>
            <Button type="submit">{t('search')}</Button>
          </form>

          <div className="flex flex-wrap items-center gap-2 border-b border-border/50 px-(--card-spacing) py-2 last:border-b-0">
            {global.map((s) => (
              <span key={s.id} className="inline-flex items-center gap-1">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    const nq = s.spec.q ?? ''
                    const nl = s.spec.level ?? ''
                    const nr =
                      RANGE_KEYS.find((k) => k === s.spec.range) ?? '1h'
                    const ns = s.spec.source ?? 'app'
                    setQ(nq)
                    setLevel(nl)
                    setRange(nr)
                    setSource(ns)
                    run(nq, nl, nr, ns)
                  }}
                >
                  {s.name}
                </Button>
                {s.mine ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => setDoomed(s)}
                    aria-label={t('deleteSaved', { name: s.name })}
                  >
                    {t('delete')}
                  </Button>
                ) : null}
              </span>
            ))}
            <Input
              className="w-48"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t('saveName')}
              aria-label={t('saveName')}
            />
            <Button
              variant="outline"
              size="sm"
              disabled={name.trim() === '' || save.isPending}
              onClick={() =>
                save.mutate(
                  { name: name.trim(), spec: { q, level, range, source } },
                  { onSuccess: () => setName('') },
                )
              }
            >
              {t('save')}
            </Button>
            {save.isError ? (
              <p role="alert" className="w-full text-sm text-destructive">
                {save.error.message}
              </p>
            ) : null}
          </div>

          {submitted ? (
            <LogVolumeChart params={submitted} onSelect={zoom} />
          ) : null}

          {result.isFetching ? (
            <div
              aria-hidden="true"
              className="space-y-2 px-(--card-spacing) font-mono"
            >
              {Array.from({ length: 4 }, (_, i) => (
                <div
                  key={i}
                  className="h-4 animate-pulse rounded bg-muted motion-reduce:animate-none"
                />
              ))}
            </div>
          ) : null}
          {result.isError ? (
            <div className="px-(--card-spacing)">
              <LoadError
                title={t('errorTitle')}
                error={result.error}
                onRetry={() => void result.refetch()}
              />
            </div>
          ) : null}
          {submitted && result.data && !result.isFetching ? (
            result.data.entries.length === 0 ? (
              <EmptyState
                className="rounded-none border-0 px-(--card-spacing)"
                kind="no-results"
                icon={<SearchGlassIcon className="size-6" />}
                title={t('emptyTitle')}
                description={t('emptyDescription')}
                action={
                  range === '7d' ? undefined : (
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => {
                        setRange('7d')
                        run(q, level, '7d', source)
                      }}
                    >
                      {t('searchWeek')}
                    </Button>
                  )
                }
              />
            ) : (
              <>
                <p className="border-b border-border/50 px-(--card-spacing) py-2 text-sm text-muted-foreground">
                  {t('summary', {
                    shown: result.data.entries.length,
                    total: result.data.total,
                    apps: result.data.apps_searched,
                  })}
                  {result.data.apps_skipped > 0
                    ? ` ${t('skipped', { count: result.data.apps_skipped })}`
                    : ''}
                </p>
                <SearchResultActions
                  params={submitted}
                  entries={result.data.entries}
                />
                <ul className="divide-y divide-border/50 font-mono text-xs">
                  {result.data.entries.map((e, i) => (
                    <li
                      key={`${e.timestamp}-${e.app}-${i}`}
                      className="flex gap-3 px-(--card-spacing) py-1.5"
                    >
                      <span className="shrink-0 text-muted-foreground">
                        {formatDateTime(e.timestamp)}
                      </span>
                      <span className="shrink-0 font-semibold">
                        {e.source === 'app' ? (
                          <LogsAroundLink app={e.app} at={e.timestamp}>
                            {e.app}
                          </LogsAroundLink>
                        ) : (
                          `${t(`source.${e.source}`)}: ${e.app}`
                        )}
                      </span>
                      <span className="min-w-0 break-all">{e.message}</span>
                    </li>
                  ))}
                </ul>
              </>
            )
          ) : null}
        </Card>
      )}
      {mode === 'search' ? (
        <ScopedAlerts query={q} level={level} source={source} />
      ) : null}
      <SavedRemoveConfirm
        item={doomed}
        pending={del.isPending}
        error={del.error?.message}
        onCancel={() => {
          setDoomed(null)
          del.reset()
        }}
        onConfirm={(id) => del.mutate(id, { onSuccess: () => setDoomed(null) })}
      />
    </div>
  )
}

// ref: 47a7001f8896

// ref: e8a636e5ae28
