// "Trace a request": match the URL to a route, then ask the server which rules
// it runs. The steps are the server's own explanation, never guessed here.
import { useId, useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { RouteGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { parseTraceInput } from './proxyModel'
import { traceCommand } from './routeCommands'
import type { useTrace } from './useTrace'
import { ClipReveal } from '@/components/ui/ClipReveal'

const METHODS = ['GET', 'HEAD', 'POST', 'PUT', 'DELETE', 'OPTIONS']

const METHOD_TONE: Record<string, string> = {
  GET: 'bg-emerald-500/15 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300',
  HEAD: 'bg-violet-500/15 text-violet-700 dark:bg-violet-500/15 dark:text-violet-300',
  POST: 'bg-sky-500/15 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300',
  PUT: 'bg-amber-500/15 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300',
  DELETE: 'bg-red-500/15 text-red-700 dark:bg-red-500/15 dark:text-red-300',
  OPTIONS: 'bg-muted text-foreground dark:bg-muted',
}

type Tone = 'start' | 'pass' | 'guard' | 'redirect' | 'block' | 'end'

const DOT: Record<Tone, string> = {
  start: 'bg-sky-500',
  pass: 'bg-emerald-500',
  guard: 'bg-amber-500',
  redirect: 'bg-amber-500',
  block: 'bg-red-500',
  end: 'bg-emerald-500',
}

const CARD: Record<Tone, string> = {
  start: 'bg-muted/60',
  pass: 'bg-muted/60',
  guard: 'bg-amber-500/10',
  redirect: 'bg-amber-500/10',
  block: 'bg-red-500/10',
  end: 'bg-emerald-500/10 ring-1 ring-emerald-500/30',
}

function toneOf(step: {
  stage: string
  outcome: string
  final?: boolean
}): 'pass' | 'guard' | 'redirect' | 'block' {
  if (step.final && /\d{3} redirect to /.test(step.outcome)) return 'redirect'
  if (step.final && step.stage !== 'forwarders') return 'block'
  if (step.stage === 'geo' || step.stage === 'shield') return 'guard'
  return 'pass'
}

// The command bar in the page header. The result is drawn by TraceResult.
export function TraceBar({
  state,
  examples = [],
}: {
  state: ReturnType<typeof useTrace>
  examples?: string[]
}) {
  const { t } = useTranslation('proxyPage')
  const [url, setUrl] = useState('')
  const [method, setMethod] = useState('GET')
  const [invalid, setInvalid] = useState(false)
  const errorId = useId()

  const run = (value: string) => {
    const parsed = parseTraceInput(value)
    setInvalid(parsed === null)
    if (!parsed) return state.clear()
    state.run(parsed.host, parsed.path, method)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    run(url || (examples[0] ?? ''))
  }

  return (
    <div className="min-w-0 space-y-1.5">
      <form
        onSubmit={submit}
        noValidate
        aria-label={t('trace.title')}
        className={cn(
          'flex items-center gap-1 rounded-xl border border-input bg-background p-1 focus-within:border-ring focus-within:ring-2 focus-within:ring-ring',
          invalid && 'border-destructive',
        )}
      >
        <Select value={method} onValueChange={(v) => setMethod(String(v))}>
          <SelectTrigger
            aria-label={t('trace.method')}
            className={cn(
              'shrink-0 border-0 font-mono font-semibold shadow-none dark:border-0',
              METHOD_TONE[method],
            )}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {METHODS.map((m) => (
              <SelectItem key={m} value={m}>
                {m}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <input
          aria-label={t('trace.url')}
          value={url}
          placeholder={examples[0] ?? 'app.example.com/path'}
          onChange={(e) => setUrl(e.target.value)}
          aria-invalid={invalid || undefined}
          aria-describedby={invalid ? errorId : undefined}
          autoComplete="off"
          spellCheck={false}
          className="h-9 min-w-0 flex-1 bg-transparent px-2 font-mono text-sm outline-none placeholder:text-muted-foreground"
        />
        <Button type="submit" className="shrink-0">
          <RouteGlassIcon className="size-4" aria-hidden="true" />
          {t('trace.run')}
        </Button>
      </form>
      {invalid ? (
        <p id={errorId} role="alert" className="text-sm text-destructive">
          {t('trace.invalid')}
        </p>
      ) : null}
      {examples.length > 0 ? (
        <div className="flex h-7 flex-wrap items-center gap-2 overflow-hidden text-xs">
          <span className="text-muted-foreground">{t('trace.try')}</span>
          {examples.map((domain) => (
            <button
              key={domain}
              type="button"
              onClick={() => {
                setUrl(domain)
                run(domain)
              }}
              className="max-w-full truncate rounded-full bg-muted px-2.5 py-1 font-mono outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
            >
              <ClipReveal text={domain} />
              {domain}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  )
}

export function TraceResult({ state }: { state: ReturnType<typeof useTrace> }) {
  const { t } = useTranslation('proxyPage')
  const titleId = useId()
  return (
    <div id="proxy-trace" aria-live="polite">
      {state.trace ? (
        <section
          aria-labelledby={titleId}
          className="mt-(--glinr-page-gap) space-y-3 rounded-xl bg-card p-4 shadow-sm"
        >
          <div className="flex items-center justify-between gap-3">
            <h2
              id={titleId}
              className="flex items-center gap-2 text-base font-semibold"
            >
              <RouteGlassIcon
                className="size-5 text-primary"
                aria-hidden="true"
              />
              {t('trace.title')}
            </h2>
            <Button size="sm" variant="ghost" onClick={() => state.clear()}>
              {t('trace.clear')}
            </Button>
          </div>
          <TracePath state={state} />
        </section>
      ) : null}
    </div>
  )
}

// The request drawn as stops on one line: request, domain, rules, target.
function TracePath({ state }: { state: ReturnType<typeof useTrace> }) {
  const { t } = useTranslation('proxyPage')
  const { trace, preview, destination } = state
  if (!trace) return null
  const { row } = trace
  const app = state.previewed

  return (
    <div className="space-y-2">
      <ol>
        <Stop tone="start" label={t('trace.request')}>
          {`${trace.method} ${trace.host}${trace.path}`}
        </Stop>
        {row ? (
          <Stop tone="pass" label={t('trace.matched')}>
            {row.domain}
          </Stop>
        ) : null}
        {app && destination
          ? preview.data?.steps.map((s, i) => {
              const tone = toneOf(s)
              return (
                <Stop
                  key={i}
                  tone={tone}
                  label={t(`trace.stage.${s.stage}`, {
                    defaultValue: s.stage,
                  })}
                  badge={t(`trace.state.${tone}`)}
                >
                  {s.outcome}
                </Stop>
              )
            })
          : null}
        {destination ? (
          <Stop
            last
            tone={
              destination.kind === 'stopped'
                ? 'block'
                : destination.kind === 'redirect'
                  ? 'redirect'
                  : 'end'
            }
            label={t(`trace.result.${destination.kind}`)}
          >
            {destination.label}
          </Stop>
        ) : null}
        {!row ? (
          <Stop last tone="block" label={t('trace.state.block')}>
            {t('trace.noRoute', { host: trace.host })}
          </Stop>
        ) : null}
      </ol>
      {!row ? (
        <Button
          size="sm"
          variant="outline"
          render={<Link to="/domains" search={{ add: 1 }} />}
        >
          {t('actions.domain.title')}
        </Button>
      ) : null}
      {app && preview.isError ? (
        <div className="flex flex-wrap items-center gap-3 rounded-lg bg-muted p-3 text-sm">
          <span>{t('trace.failed')}</span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => void preview.refetch()}
          >
            {t('retry')}
          </Button>
        </div>
      ) : null}
      {app && preview.isFetching && !destination ? (
        <p className="text-sm text-muted-foreground">{t('trace.running')}</p>
      ) : null}
      {row ? (
        <div className="flex items-center gap-2 rounded-lg bg-muted/40 py-1 pr-1 pl-3">
          <span className="sr-only">{t('trace.copy')}</span>
          <code className="min-w-0 flex-1 overflow-x-auto text-xs whitespace-nowrap">
            {traceCommand(row, trace.path, trace.method)}
          </code>
          <CopyButton
            value={traceCommand(row, trace.path, trace.method)}
            title={t('trace.copy')}
          />
        </div>
      ) : null}
    </div>
  )
}

function Stop({
  tone,
  label,
  badge,
  last,
  children,
}: {
  tone: Tone
  label: string
  badge?: string
  last?: boolean
  children: ReactNode
}) {
  return (
    <li className="grid grid-cols-[1rem_minmax(0,1fr)] gap-3">
      <span aria-hidden="true" className="flex flex-col items-center">
        <span
          className={cn('mt-3.5 size-3 shrink-0 rounded-full', DOT[tone])}
        />
        {last ? null : <span className="-mb-3.5 w-0.5 flex-1 bg-border" />}
      </span>
      <div className={cn('mb-2 rounded-lg px-3 py-2', CARD[tone])}>
        <p className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <span>{label}</span>
          {badge ? (
            <span className="font-medium text-foreground">{badge}</span>
          ) : null}
        </p>
        <p className="font-mono text-sm break-all">{children}</p>
      </div>
    </li>
  )
}

// ref: 984af1e7185d
