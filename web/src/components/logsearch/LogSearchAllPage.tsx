import { lazy, Suspense, useState } from 'react'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { Card } from '../ui/card'
import { PageHeader } from '../shell/PageHeader'
import { Input } from '../ui/input'
import { NativeSelect } from '../ui/native-select'
import { EmptyState } from '../ui/empty-state'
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

const RANGE_KEYS = ['15m', '1h', '6h', '24h', '7d'] as const
type RangeKey = (typeof RANGE_KEYS)[number]
const RANGES: Record<RangeKey, number> = {
  '15m': 15 * 60_000,
  '1h': 60 * 60_000,
  '6h': 6 * 60 * 60_000,
  '24h': 24 * 60 * 60_000,
  '7d': 7 * 24 * 60 * 60_000,
}
const SOURCE_KEYS = ['app', 'node', 'hub'] as const
const LEVELS = ['', 'debug', 'info', 'warn', 'error', 'fatal']

const LiveTailPanel = lazy(() => import('./LiveTailPanel'))

export function LogSearchAllPage() {
  const tLive = useUntypedNamespaceT('liveTail')
  const t = useUntypedNamespaceT('logSearchAll')
  // Shareable state: the query string seeds the form and follows each search.
  const initial = new URLSearchParams(window.location.search)
  const [mode, setMode] = useState<'search' | 'live'>(
    initial.get('mode') === 'live' ? 'live' : 'search',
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
  const [submitted, setSubmitted] = useState<AllLogSearchParams | null>(null)
  const result = useAllLogSearch(submitted)
  const saved = useSavedLogQueries('')
  const save = useSaveLogQuery('')
  const del = useDeleteLogQuery('')

  const run = () => {
    const now = Date.now()
    const next = new URLSearchParams({ q, level, range, source })
    window.history.replaceState(null, '', `?${next.toString()}`)
    setSubmitted({
      q,
      level,
      sources: [source],
      fromIso: new Date(now - RANGES[range]).toISOString(),
      toIso: new Date(now).toISOString(),
    })
  }
  const global = (saved.data ?? []).filter((s) => !s.app)

  return (
    <div className="flex flex-col gap-4 p-6">
      <PageHeader title={t('title')} />
      <div className="flex gap-1" role="group" aria-label={tLive('mode')}>
        {(['search', 'live'] as const).map((m) => (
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
                m === 'live' ? '?mode=live' : window.location.pathname,
              )
              setMode(m)
            }}
          >
            {tLive(`modes.${m}`)}
          </Button>
        ))}
      </div>
      {mode === 'live' ? (
        <Suspense
          fallback={
            <div className="h-64 animate-pulse rounded-lg bg-muted motion-reduce:animate-none" />
          }
        >
          <LiveTailPanel />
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
                    setQ(s.spec.q ?? '')
                    setLevel(s.spec.level ?? '')
                    setRange(RANGE_KEYS.find((k) => k === s.spec.range) ?? '1h')
                  }}
                >
                  {s.name}
                </Button>
                {s.mine ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => del.mutate(s.id)}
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
                  { name: name.trim(), spec: { q, level, range } },
                  { onSuccess: () => setName('') },
                )
              }
            >
              {t('save')}
            </Button>
          </div>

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
            <EmptyState
              className="rounded-none border-0 px-(--card-spacing)"
              kind="error"
              icon={<SearchGlassIcon className="size-6" />}
              title={t('errorTitle')}
              description={result.error.message}
            />
          ) : null}
          {submitted && result.data && !result.isFetching ? (
            result.data.entries.length === 0 ? (
              <EmptyState
                className="rounded-none border-0 px-(--card-spacing)"
                kind="no-results"
                icon={<SearchGlassIcon className="size-6" />}
                title={t('emptyTitle')}
                description={t('emptyDescription')}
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
                        {e.source === 'app'
                          ? e.app
                          : `${t(`source.${e.source}`)}: ${e.app}`}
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
    </div>
  )
}

// ref: 47a7001f8896

// ref: e8a636e5ae28
