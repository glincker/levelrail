import { useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useAppListOptional } from '@/queries/apps'
import { accessSearchQueryOptions } from '@/queries/accessLogSearch'
import { useAllLogSearch } from '@/queries/logSearchAll'
import {
  APP_BOUND_SOURCES,
  sinceToRange,
  useDnsQueries,
  type QuerySource,
} from '@/queries/querySurface'
import { AccessRows, DnsRows, LogRows } from './QueryResults'
import { QuerySourceOff } from './QuerySourceOff'
import { QueryAlertAction } from './QueryAlertAction'
import { logAlertPrefill } from '@/lib/queryAlertPrefill'
import { ChangesBlock, MetricsBlock, TracesBlock } from './QueryBlocks'
import { QuerySaved } from './QuerySaved'
import { QueryTray } from './QueryTray'
import {
  addBlock,
  QUERY_METRICS,
  type PinnedBlock,
} from '@/queries/queryBlocks'

const SOURCES = [
  'logs',
  'access',
  'dns',
  'metrics',
  'traces',
  'changes',
] as const satisfies readonly QuerySource[]
const SINCE = ['15m', '1h', '24h'] as const
const LEVELS = ['', 'warn', 'error'] as const
const RCODES = ['', 'noerror', 'nxdomain', 'servfail'] as const

interface Draft {
  q: string
  since: string
  level: string
  app: string
  status: string
  rcode: string
  metric: string
}

const START: Draft = {
  q: '',
  since: '1h',
  level: '',
  app: '',
  status: '',
  rcode: '',
  metric: QUERY_METRICS[0],
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-sm text-muted-foreground">
      {label}
      {children}
    </label>
  )
}

/** QuerySurface runs one search over logs, access or DNS with per-source filters. */
export function QuerySurface({
  initialSource = 'logs',
}: {
  initialSource?: QuerySource
}) {
  const { t } = useTranslation('query')
  const [source, setSource] = useState<QuerySource>(initialSource)
  const [draft, setDraft] = useState<Draft>(START)
  const [applied, setApplied] = useState<{ draft: Draft; at: number } | null>(
    null,
  )
  const [pinned, setPinned] = useState<PinnedBlock[]>([])
  const apps = useAppListOptional().data ?? []
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))

  const run = applied?.draft ?? START
  const logParams = useMemo(
    () =>
      applied && source === 'logs'
        ? {
            q: run.q,
            level: run.level,
            sources: [],
            ...sinceToRange(run.since, applied.at),
          }
        : null,
    [applied, run, source],
  )
  const logs = useAllLogSearch(logParams)
  const access = useQuery({
    ...accessSearchQueryOptions(run.app, {
      status: run.status,
      method: '',
      path: '',
      q: run.q,
      since: run.since,
      cursor: '',
    }),
    enabled: source === 'access' && applied !== null && run.app !== '',
  })
  // Fetched before Run so an off log shows its enable action at once.
  const dns = useDnsQueries(
    { app: run.app, qname: run.q, rcode: run.rcode, since: run.since },
    source === 'dns',
  )
  const dnsOff = source === 'dns' && dns.data?.enabled === false

  function submit(e: FormEvent) {
    e.preventDefault()
    setApplied({ draft, at: Date.now() })
  }

  const pin = (b: PinnedBlock) => setPinned((p) => addBlock(p, b))
  const appBound = APP_BOUND_SOURCES.includes(source)

  const needApp = appBound && draft.app === ''
  let body: ReactNode
  if (needApp) {
    body = (
      <div id="query-need-app">
        <EmptyState
          compact
          icon={<SearchGlassIcon size="1.4em" />}
          title={t('needApp.title')}
          description={t('needApp.body')}
        />
      </div>
    )
  } else if (applied && source === 'metrics') {
    body = (
      <MetricsBlock
        app={run.app}
        metric={run.metric}
        since={run.since}
        at={applied.at}
        onPin={pin}
      />
    )
  } else if (applied && source === 'traces') {
    body = <TracesBlock app={run.app} since={run.since} />
  } else if (applied && source === 'changes') {
    body = <ChangesBlock app={run.app} onPin={pin} />
  } else if (dnsOff) {
    body = <QuerySourceOff onEnabled={() => void dns.refetch()} />
  } else if (!applied) {
    body = (
      <EmptyState
        compact
        kind="first-run"
        icon={<SearchGlassIcon size="1.4em" />}
        title={t('idle.title')}
        description={t('idle.body')}
      />
    )
  } else {
    const cur = source === 'logs' ? logs : source === 'access' ? access : dns
    const count =
      source === 'logs'
        ? (logs.data?.entries.length ?? 0)
        : source === 'access'
          ? (access.data?.records.length ?? 0)
          : (dns.data?.queries?.length ?? 0)
    if (cur.isError) {
      body = (
        <p role="alert" className="text-sm text-tone-danger">
          {t('error')}
        </p>
      )
    } else if (!cur.data) {
      body = (
        <p role="status" className="text-sm text-muted-foreground">
          {t('loading')}
        </p>
      )
    } else if (count === 0) {
      body = (
        <EmptyState
          compact
          kind="no-results"
          icon={<SearchGlassIcon size="1.4em" />}
          title={t('empty.title')}
          description={t('empty.body')}
        />
      )
    } else if (source === 'logs') {
      const entries = logs.data?.entries ?? []
      const logRule = logAlertPrefill(entries, run.q, run.level, (app) =>
        t('alert.logName', { app }),
      )
      body = (
        <div className="flex flex-col gap-2">
          <div className="flex justify-end">
            <QueryAlertAction
              target={logRule ? { kind: 'logs', ...logRule } : null}
              disabledReason={t('alert.noLogApp')}
            />
          </div>
          <LogRows rows={entries} />
        </div>
      )
    } else if (source === 'access') {
      body = <AccessRows rows={access.data?.records ?? []} />
    } else {
      body = <DnsRows rows={dns.data?.queries ?? []} />
    }
  }

  return (
    <section className="flex flex-col gap-3" aria-label={t('title')}>
      <div className="sm:hidden">
        <NativeSelect
          aria-label={t('source')}
          value={source}
          onChange={(e) => setSource(e.target.value as QuerySource)}
          className="w-full"
        >
          {SOURCES.map((s) => (
            <option key={s} value={s}>
              {t(`sources.${s}`)}
            </option>
          ))}
        </NativeSelect>
      </div>
      <SegmentedControl<QuerySource>
        aria-label={t('source')}
        value={source}
        onValueChange={setSource}
        className="max-sm:hidden"
        options={SOURCES.map((s) => ({ value: s, label: t(`sources.${s}`) }))}
      />
      <form className="flex flex-wrap items-end gap-3" onSubmit={submit}>
        {source === 'logs' || source === 'access' || source === 'dns' ? (
          <Field label={t('filter.text')}>
            <Input
              value={draft.q}
              onChange={(e) => set({ q: e.target.value })}
              placeholder={t(`placeholder.${source}`)}
              className="w-64"
            />
          </Field>
        ) : null}
        {source !== 'logs' ? (
          <Field label={t('filter.app')}>
            <NativeSelect
              value={draft.app}
              onChange={(e) => set({ app: e.target.value })}
            >
              <option value="">
                {source === 'dns' ? t('filter.anyApp') : t('filter.pickApp')}
              </option>
              {apps.map((a) => (
                <option key={a.name} value={a.name}>
                  {a.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
        ) : null}
        {source === 'metrics' ? (
          <Field label={t('filter.metric')}>
            <NativeSelect
              value={draft.metric}
              onChange={(e) => set({ metric: e.target.value })}
            >
              {QUERY_METRICS.map((m) => (
                <option key={m} value={m}>
                  {t(`metric.${m}`)}
                </option>
              ))}
            </NativeSelect>
          </Field>
        ) : null}
        {source === 'logs' ? (
          <Field label={t('filter.level')}>
            <NativeSelect
              value={draft.level}
              onChange={(e) => set({ level: e.target.value })}
            >
              {LEVELS.map((l) => (
                <option key={l} value={l}>
                  {l === '' ? t('filter.anyLevel') : t(`level.${l}`)}
                </option>
              ))}
            </NativeSelect>
          </Field>
        ) : null}
        {source === 'access' ? (
          <Field label={t('filter.status')}>
            <Input
              value={draft.status}
              onChange={(e) => set({ status: e.target.value })}
              placeholder="5xx"
              className="w-24"
            />
          </Field>
        ) : null}
        {source === 'dns' ? (
          <Field label={t('filter.rcode')}>
            <NativeSelect
              value={draft.rcode}
              onChange={(e) => set({ rcode: e.target.value })}
            >
              {RCODES.map((r) => (
                <option key={r} value={r}>
                  {r === '' ? t('filter.anyRcode') : r.toUpperCase()}
                </option>
              ))}
            </NativeSelect>
          </Field>
        ) : null}
        <Field label={t('filter.since')}>
          <NativeSelect
            value={draft.since}
            onChange={(e) => set({ since: e.target.value })}
          >
            {SINCE.map((s) => (
              <option key={s} value={s}>
                {t(`since.${s}`)}
              </option>
            ))}
          </NativeSelect>
        </Field>
        <Button
          type="submit"
          disabled={needApp}
          aria-describedby={needApp ? 'query-need-app' : undefined}
        >
          <SearchGlassIcon size="1.4em" aria-hidden="true" />
          {t('run')}
        </Button>
      </form>
      {source === 'logs' ? (
        <QuerySaved
          spec={{ q: draft.q, level: draft.level, range: draft.since }}
          onLoad={(s) =>
            set({ q: s.q ?? '', level: s.level ?? '', since: s.range ?? '1h' })
          }
        />
      ) : null}
      {body}
      <QueryTray blocks={pinned} since={run.since} onChange={setPinned} />
    </section>
  )
}

// ref: a1ef11b90f6c
