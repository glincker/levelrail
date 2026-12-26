import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import {
  formatDuration,
  layoutTrace,
  logsWindow,
  traceLogsSearch,
} from '../../lib/traceTree'
import { useTrace } from '../../queries/traces'
import type { TraceSpan } from '../../types/traces'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const AXIS = 1000

function SpanDetail({ app, span }: { app: string; span: TraceSpan }) {
  const t = useUntypedNamespaceT('traces')
  const entries = Object.entries(span.attributes ?? {}).sort(([a], [b]) =>
    a.localeCompare(b),
  )
  const win = logsWindow(span)
  return (
    <section
      aria-label={t('detail.spanTitle', { name: span.name })}
      className="space-y-2 rounded-md border border-border bg-muted/40 p-3 text-xs"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <TruncatedText
          as="p"
          text={span.name}
          className="min-w-0 truncate font-mono text-sm text-foreground"
        />
        <Link
          to="/apps/$name/logs"
          params={{ name: app }}
          search={{ tab: 'search', from: win.from, to: win.to }}
          className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
        >
          {t('detail.viewLogs')}
        </Link>
      </div>
      {span.status_code === 2 && span.status_message ? (
        <p className="text-destructive">{span.status_message}</p>
      ) : null}
      <p className="text-muted-foreground">
        {t('detail.spanId')} <span className="font-mono">{span.span_id}</span>
      </p>
      <h4 className="font-medium text-foreground">{t('detail.attributes')}</h4>
      {entries.length === 0 ? (
        <p className="text-muted-foreground">{t('detail.none')}</p>
      ) : (
        <dl className="grid grid-cols-[minmax(0,12rem)_1fr] gap-x-3 gap-y-1">
          {entries.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="truncate font-mono text-muted-foreground">
                <ClipReveal text={k} />
                {k}
              </dt>
              <dd className="break-all font-mono text-foreground">
                {String(v)}
              </dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  )
}

/** TraceWaterfall draws one trace's spans as bars on a shared time axis. */
export function TraceWaterfall({ app, id }: { app: string; id: string }) {
  const t = useUntypedNamespaceT('traces')
  const { data, isPending, error } = useTrace(app, id)
  const layout = useMemo(() => layoutTrace(data ?? []), [data])
  const [spanId, setSpanId] = useState<string | null>(null)
  const selected = layout.rows.find((r) => r.span.span_id === spanId)?.span

  if (isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('detail.loading')}</p>
    )
  }
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t('list.loadError', { message: error.message })}
        </AlertDescription>
      </Alert>
    )
  }
  const logs = traceLogsSearch(data, id)
  return (
    <div className="space-y-3">
      {logs ? (
        <Link
          to="/apps/$name/logs"
          params={{ name: app }}
          search={{ tab: 'search', ...logs }}
          className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
        >
          {t('detail.traceLogs')}
        </Link>
      ) : null}
      <ol className="space-y-1" aria-label={t('detail.title', { id })}>
        {layout.rows.map(({ span, depth, left, width }) => {
          const failed = span.status_code === 2
          return (
            <li key={span.span_id}>
              <button
                type="button"
                onClick={() => {
                  setSpanId((cur) =>
                    cur === span.span_id ? null : span.span_id,
                  )
                }}
                aria-pressed={span.span_id === spanId}
                className={cn(
                  'grid w-full grid-cols-[minmax(0,14rem)_1fr_4.5rem] items-center gap-3 rounded-sm text-left text-xs outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring',
                  span.span_id === spanId && 'bg-muted/60',
                )}
              >
                <span
                  className={cn(
                    'truncate font-mono text-foreground',
                    depth === 0 ? 'pl-0' : depth === 1 ? 'pl-3' : 'pl-6',
                  )}
                >
                  <ClipReveal text={span.name} />
                  {span.name}
                </span>
                <svg
                  viewBox={`0 0 ${AXIS} 12`}
                  preserveAspectRatio="none"
                  className="h-3 w-full rounded-sm bg-muted"
                  role="img"
                  aria-label={`${span.name} ${formatDuration(span.duration_ns)}`}
                >
                  <rect
                    x={left * AXIS}
                    y={1}
                    width={Math.max(width * AXIS, 2)}
                    height={10}
                    rx={2}
                    className={failed ? 'fill-destructive' : 'fill-primary'}
                  />
                </svg>
                <span className="text-right tabular-nums text-muted-foreground">
                  {formatDuration(span.duration_ns)}
                </span>
              </button>
            </li>
          )
        })}
      </ol>
      {selected ? <SpanDetail app={app} span={selected} /> : null}
    </div>
  )
}
