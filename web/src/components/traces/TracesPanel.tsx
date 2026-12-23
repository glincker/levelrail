import { BinaryTreeGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { Switch } from '@/components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { formatDuration } from '../../lib/traceTree'
import { useTraces, useTracing } from '../../queries/traces'
import { TraceSwitchCard } from './TraceSwitchCard'
import { TraceWaterfall } from './TraceWaterfall'
import { TracingSetupCard } from './TracingSetupCard'
import { formatTime } from '@/lib/formatDate'
import {
  DEFAULT_WINDOW,
  TRACE_WINDOWS as WINDOWS,
  parseTracesSearch,
  type TracesSearch,
} from '../../lib/tracesSearch'
import { ClipReveal } from '@/components/ui/ClipReveal'

const SETUP_ID = 'tracing-setup'

/** TracesPanel is the app's Traces section: setup, filters, list, waterfall. */
export function TracesPanel({
  app,
  search,
  onSearch,
}: {
  app: string
  search: TracesSearch
  onSearch: (next: TracesSearch) => void
}) {
  const { t } = useTranslation('traces')
  const windowMinutes = search.window ?? DEFAULT_WINDOW
  const errorsOnly = search.errors ?? false
  const minMs = search.min ? String(search.min) : ''
  const selected = search.trace ?? null
  const update = (patch: Partial<TracesSearch>) => {
    onSearch(parseTracesSearch({ ...search, ...patch }))
  }
  const tracing = useTracing(app)
  const tracingOff = tracing.data ? !tracing.data.enabled : false
  const list = useTraces(app, {
    errorsOnly,
    minMs: Number(minMs) > 0 ? Number(minMs) : 0,
    windowMinutes: Number(windowMinutes),
  })

  const inList = list.data?.some((tr) => tr.trace_id === selected) ?? true

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      <div id={SETUP_ID} className="space-y-4">
        <TraceSwitchCard app={app} />
        <TracingSetupCard app={app} />
      </div>

      {selected && !inList ? (
        <Card>
          <CardHeader className="flex-row items-center justify-between gap-3">
            <CardTitle className="truncate font-mono text-sm">
              {t('detail.title', { id: selected })}
            </CardTitle>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                update({ trace: undefined })
              }}
            >
              {t('detail.close')}
            </Button>
          </CardHeader>
          <CardContent>
            <TraceWaterfall app={app} id={selected} />
          </CardContent>
        </Card>
      ) : null}

      <Card>
        <CardHeader className="gap-3">
          <CardTitle>{t('title')}</CardTitle>
          <div className="flex flex-wrap items-end gap-4">
            <label className="space-y-1 text-xs text-muted-foreground">
              {t('filters.window')}
              <Select
                value={windowMinutes}
                onValueChange={(v) => {
                  if (typeof v === 'string')
                    update({ window: WINDOWS.find((w) => w === v) })
                }}
              >
                <SelectTrigger className="w-44">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {WINDOWS.map((w) => (
                    <SelectItem key={w} value={w}>
                      {t(`filters.last${w}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </label>
            <label className="space-y-1 text-xs text-muted-foreground">
              {t('filters.minMs')}
              <Input
                type="number"
                min={0}
                value={minMs}
                className="w-32"
                onChange={(e) => {
                  update({ min: Number(e.target.value) })
                }}
              />
            </label>
            <label className="flex items-center gap-2 pb-2 text-sm text-foreground">
              <Switch
                checked={errorsOnly}
                onCheckedChange={(v) => {
                  update({ errors: v })
                }}
              />
              {t('filters.errorsOnly')}
            </label>
          </div>
        </CardHeader>
        <CardContent className="space-y-3">
          {list.error ? (
            <Alert variant="destructive">
              <AlertDescription>
                {t('list.loadError', { message: list.error.message })}
              </AlertDescription>
            </Alert>
          ) : null}
          {list.isPending ? <ListSkeleton rows={5} /> : null}
          {list.data && list.data.length === 0 ? (
            <EmptyState
              compact
              icon={<BinaryTreeGlassIcon className="size-5" />}
              title={t('list.emptyTitle')}
              description={tracingOff ? t('list.emptyOff') : t('list.empty')}
              action={
                tracingOff ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      document
                        .getElementById(SETUP_ID)
                        ?.scrollIntoView({ behavior: 'smooth' })
                    }}
                  >
                    {t('list.emptyAction')}
                  </Button>
                ) : undefined
              }
            />
          ) : null}
          {list.data && list.data.length > 0 ? (
            <ul className="divide-y divide-border">
              {list.data.map((tr) => (
                <li key={tr.trace_id}>
                  <button
                    type="button"
                    onClick={() => {
                      update({
                        trace:
                          selected === tr.trace_id ? undefined : tr.trace_id,
                      })
                    }}
                    aria-expanded={selected === tr.trace_id}
                    className={cn(
                      'grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 px-2 py-2 text-left text-sm outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring sm:grid-cols-[minmax(0,1fr)_auto_auto_auto]',
                      selected === tr.trace_id && 'bg-muted/60',
                    )}
                  >
                    <span className="min-w-0">
                      <span className="block truncate font-medium text-foreground">
                        <ClipReveal text={tr.root_name} />
                        {tr.root_name}
                      </span>
                      <span className="block text-xs text-muted-foreground">
                        {formatTime(new Date(tr.start_ns / 1_000_000))}{' '}
                        <span className="font-mono">
                          {tr.trace_id.slice(0, 8)}
                        </span>
                      </span>
                    </span>
                    <span className="tabular-nums text-muted-foreground">
                      {formatDuration(tr.duration_ns)}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t('list.spans')} {tr.spans}
                    </span>
                    {tr.errors > 0 ? (
                      <Badge variant="destructive">
                        {t('detail.error')} {tr.errors}
                      </Badge>
                    ) : (
                      <span
                        aria-hidden="true"
                        className="hidden w-12 sm:block"
                      />
                    )}
                  </button>
                  {selected === tr.trace_id ? (
                    <div className="px-2 pb-4 pt-2">
                      <TraceWaterfall app={app} id={tr.trace_id} />
                    </div>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : null}
        </CardContent>
      </Card>
    </div>
  )
}
