import { copyText } from '@/lib/clipboard'
import { useEffect, useId, useRef, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  ChevronLeftGlassIcon,
  ChevronRightGlassIcon,
  ClockGlassIcon,
  CopyGlassIcon,
  GitCompareGlassIcon,
  RocketGlassIcon,
  SettingsGlassIcon,
  UndoGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { formatDateTime } from '@/lib/formatDate'
import type { ConfigRevision } from '../../queries/appConfigRevisions'
import {
  useAppDiff,
  useAppStateAt,
  useRevertToTime,
  type TimeTravelState,
} from '../../queries/appTimeTravel'
import type { DeployAttempt } from '../../types/deployAttempt'
import {
  buildTimePoints,
  type TimePoint,
  type TimePointKind,
} from './timeTravelPoints'
import { ClipReveal } from '@/components/ui/ClipReveal'

const DASH = '-'
const SHORT_SHA = 7
const LINK_PARAM = 'tt'
const COPIED_MS = 1500
const HOUR_MS = 3_600_000
const SHORT_DATE_TIME: Intl.DateTimeFormatOptions = {
  month: 'short',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
}

type Range = '1h' | '24h' | '7d' | 'all'
const RANGES: ReadonlyArray<{ id: Range; ms: number }> = [
  { id: '1h', ms: HOUR_MS },
  { id: '24h', ms: 24 * HOUR_MS },
  { id: '7d', ms: 7 * 24 * HOUR_MS },
  { id: 'all', ms: Infinity },
]

const MARKER_TONE: Record<TimePointKind, string> = {
  deploy: 'h-2 bg-primary',
  revision: 'h-1 bg-muted-foreground',
  rollback: 'h-2 bg-tone-warning-solid',
}
const KIND_KEY: Record<TimePointKind, string> = {
  deploy: 'kindDeploy',
  revision: 'kindRevision',
  rollback: 'kindRollback',
}
const KIND_ICON = {
  deploy: RocketGlassIcon,
  revision: SettingsGlassIcon,
  rollback: UndoGlassIcon,
}

type Change = { kind: string; field: string; from?: string; to?: string }
type ChangeClass = 'added' | 'changed' | 'removed'

function line(c: Change) {
  return `${c.kind} ${c.field}: ${c.from || DASH} > ${c.to || DASH}`
}

function classify(c: Change): ChangeClass {
  if (!c.from) return 'added'
  if (!c.to) return 'removed'
  return 'changed'
}

const CHIP_TONE: Record<ChangeClass, string> = {
  added: 'bg-tone-success-soft text-tone-success',
  changed: 'bg-tone-warning-soft text-tone-warning',
  removed: 'bg-tone-danger-soft text-tone-danger',
}

function linkedAt(points: readonly TimePoint[]): string | null {
  if (typeof window === 'undefined') return null
  const raw = new URLSearchParams(window.location.search).get(LINK_PARAM)
  const want = raw ? Date.parse(raw) : Number.NaN
  const first = points[0]
  if (Number.isNaN(want) || first === undefined) return null
  let best = first
  for (const p of points) {
    if (
      Math.abs(Date.parse(p.at) - want) < Math.abs(Date.parse(best.at) - want)
    )
      best = p
  }
  return best.at
}

function Facts({ state }: Readonly<{ state: TimeTravelState }>) {
  const t = useUntypedNamespaceT('appTimeTravel')
  const keys = state.env_keys ?? []
  const domains = state.domains ?? []
  return (
    <dl className="flex flex-wrap gap-x-4 gap-y-0.5 text-xs">
      <Fact label={t('revision')}>{`#${state.revision.n}`}</Fact>
      <Fact label={t('replicas')}>{String(state.replicas)}</Fact>
      <Fact label={t('envKeys')}>
        {keys.length > 0 ? keys.join(', ') : DASH}
      </Fact>
      <Fact label={t('domains')}>
        {domains.length > 0 ? domains.join(', ') : DASH}
      </Fact>
      <Fact label={t('image')}>{state.deploy?.image ?? DASH}</Fact>
      <Fact label={t('commit')}>
        {state.deploy?.commit_sha?.slice(0, SHORT_SHA) ?? DASH}
      </Fact>
    </dl>
  )
}

function Fact({
  label,
  children,
}: Readonly<{ label: string; children: string }>) {
  return (
    <div className="flex min-w-0 max-w-64 gap-1">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="truncate font-mono text-foreground">
        <ClipReveal text={children} />
        {children}
      </dd>
    </div>
  )
}

function InlineError({
  message,
  onRetry,
}: Readonly<{ message: string; onRetry: () => void }>) {
  const t = useUntypedNamespaceT('appTimeTravel')
  return (
    <p
      role="status"
      className="flex items-center gap-2 text-xs text-muted-foreground"
    >
      <span className="min-w-0 truncate">
        {t('loadFailed')}: {message}
      </span>
      <Button variant="ghost" size="xs" onClick={onRetry}>
        {t('retry')}
      </Button>
    </p>
  )
}

function DiffList({ changes }: Readonly<{ changes: readonly Change[] }>) {
  const t = useUntypedNamespaceT('appTimeTravel')
  if (changes.length === 0) {
    return (
      <span className="inline-flex w-fit rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
        {t('none')}
      </span>
    )
  }
  const counts: Record<ChangeClass, number> = {
    added: 0,
    changed: 0,
    removed: 0,
  }
  for (const c of changes) counts[classify(c)] += 1
  return (
    <div className="space-y-1.5">
      <p className="flex flex-wrap items-center gap-1.5 text-xs">
        <span className="font-medium text-foreground">
          {t('summary', { count: changes.length })}
        </span>
        {(Object.keys(counts) as ChangeClass[])
          .filter((k) => counts[k] > 0)
          .map((k) => (
            <span
              key={k}
              className={cn('rounded-full px-2 py-0.5', CHIP_TONE[k])}
            >
              {counts[k]} {t(k)}
            </span>
          ))}
      </p>
      <ul className="grid max-h-36 gap-x-4 gap-y-0.5 overflow-y-auto font-mono text-xs text-muted-foreground sm:grid-cols-2">
        {changes.map((c, i) => (
          <li
            key={`${c.kind}-${c.field}-${i}`}
            className="flex min-w-0 items-baseline gap-1.5"
          >
            <span
              className={cn(
                'shrink-0 rounded px-1 text-[0.65rem] uppercase',
                CHIP_TONE[classify(c)],
              )}
            >
              {t(classify(c))}
            </span>
            <span className="truncate">
              <ClipReveal text={line(c)} />
              {line(c)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

// Slider over the app's revisions and deploys: shows the composed state at the
// chosen moment, a diff against now, and a confirmed revert to that moment.
export function AppTimeTravel({
  appName,
  revisions,
  attempts,
}: Readonly<{
  appName: string
  revisions: readonly ConfigRevision[]
  attempts: readonly DeployAttempt[]
}>) {
  const t = useUntypedNamespaceT('appTimeTravel')
  const sliderId = useId()
  const all = buildTimePoints(revisions, attempts)
  const [now] = useState(() => new Date().toISOString())
  const [range, setRange] = useState<Range>('all')
  const [pickedAt, setPickedAt] = useState<string | null>(() => linkedAt(all))
  const [plan, setPlan] = useState<ReadonlyArray<string> | null>(null)
  const [showDiff, setShowDiff] = useState(true)
  const [copied, setCopied] = useState(false)
  const copyTimer = useRef<number | null>(null)
  useEffect(
    () => () => {
      if (copyTimer.current !== null) window.clearTimeout(copyTimer.current)
    },
    [],
  )

  const windowMs = RANGES.find((r) => r.id === range)?.ms ?? Infinity
  const nowMs = Date.parse(now)
  const inRange = all.filter((p) => nowMs - Date.parse(p.at) <= windowMs)
  const points = inRange.length >= 2 ? inRange : all
  const found = points.findIndex((p) => p.at === pickedAt)
  const index = found >= 0 ? found : Math.max(points.length - 1, 0)
  const point = points[index]
  const at = point?.at ?? now
  const state = useAppStateAt(appName, at)
  const diff = useAppDiff(appName, at, now)
  const revert = useRevertToTime(appName)
  if (all.length < 2) return null

  const isLatest = index === points.length - 1
  const changes = diff.data?.changes ?? []
  const kind = point?.kind ?? 'revision'
  const Icon = KIND_ICON[kind]
  const deployId = point?.deployId

  const step = (to: number) => {
    const next = points[Math.min(Math.max(to, 0), points.length - 1)]
    if (next) setPickedAt(next.at)
  }

  const preview = () => {
    revert.mutate(
      { t: at, dryRun: true },
      {
        onSuccess: (res) => {
          setPlan(
            res.changes.length === 0 ? [t('none')] : res.changes.map(line),
          )
        },
      },
    )
  }

  const copyLink = () => {
    const url = new URL(window.location.href)
    url.searchParams.set(LINK_PARAM, at)
    void copyText(url.toString(), () => {
      setCopied(true)
      copyTimer.current = window.setTimeout(() => {
        setCopied(false)
      }, COPIED_MS)
    })
  }

  const jump = () => {
    document
      .getElementById(`deploy-${deployId ?? ''}`)
      ?.scrollIntoView({ block: 'center' })
  }

  const loading = state.isLoading && !state.data

  return (
    <section
      aria-label={t('title')}
      aria-busy={loading}
      className="rounded-lg border bg-card px-3 py-1.5"
    >
      {loading ? (
        <Skeleton className="h-8 w-full" />
      ) : (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <h3 className="flex items-center gap-1.5 text-sm font-medium">
            <ClockGlassIcon
              className="size-4 text-muted-foreground"
              aria-hidden="true"
            />
            {t('title')}
          </h3>
          <div
            role="group"
            aria-label={t('ranges')}
            className="flex items-center gap-0.5"
          >
            {RANGES.map((r) => (
              <Button
                key={r.id}
                variant={r.id === range ? 'secondary' : 'ghost'}
                size="xs"
                aria-pressed={r.id === range}
                onClick={() => {
                  setRange(r.id)
                }}
              >
                {t(`range_${r.id}`)}
              </Button>
            ))}
          </div>
          <div className="flex min-w-48 flex-1 basis-56 items-center gap-1">
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={t('prev')}
              disabled={index === 0}
              onClick={() => {
                step(index - 1)
              }}
            >
              <ChevronLeftGlassIcon aria-hidden="true" />
            </Button>
            <div className="min-w-0 flex-1">
              <label htmlFor={sliderId} className="sr-only">
                {t('slider')}
              </label>
              <input
                id={sliderId}
                type="range"
                min={0}
                max={points.length - 1}
                step={1}
                value={index}
                onChange={(e) => {
                  step(Number(e.target.value))
                }}
                aria-valuetext={`${t(KIND_KEY[kind])}, ${formatDateTime(at)}`}
                className="relative z-10 block h-3 w-full cursor-pointer appearance-none bg-transparent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-(--glinr-accent-ring) [&::-moz-range-thumb]:size-3 [&::-moz-range-thumb]:rounded-full [&::-moz-range-thumb]:border-0 [&::-moz-range-thumb]:bg-primary [&::-moz-range-track]:h-1 [&::-moz-range-track]:rounded-full [&::-moz-range-track]:bg-border [&::-webkit-slider-runnable-track]:h-1 [&::-webkit-slider-runnable-track]:rounded-full [&::-webkit-slider-runnable-track]:bg-border [&::-webkit-slider-thumb]:-mt-1 [&::-webkit-slider-thumb]:size-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-primary"
              />
              <ul
                aria-label={t('markers')}
                className="flex h-2.5 items-start justify-between px-1.5"
              >
                {points.map((p, i) => (
                  <li
                    key={`${p.at}-${p.kind}`}
                    data-testid="tt-marker"
                    data-kind={p.kind}
                    title={`${t(KIND_KEY[p.kind])} · ${formatDateTime(p.at)}`}
                    className={cn(
                      'w-1 rounded-full',
                      i === index ? 'h-2.5 bg-foreground' : MARKER_TONE[p.kind],
                    )}
                  />
                ))}
              </ul>
            </div>
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={t('next')}
              disabled={isLatest}
              onClick={() => {
                step(index + 1)
              }}
            >
              <ChevronRightGlassIcon aria-hidden="true" />
            </Button>
          </div>
          <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-x-3 gap-y-1">
            <span
              className="inline-flex min-w-0 items-center gap-1 text-xs text-foreground"
              aria-live="polite"
            >
              <Icon className="size-4 shrink-0" aria-hidden="true" />
              <span className="shrink-0">{t(KIND_KEY[kind])}</span>
              <time
                dateTime={at}
                className="min-w-0 truncate text-muted-foreground"
              >
                <span className="max-sm:hidden">{formatDateTime(at)}</span>
                <span className="sm:hidden">
                  {formatDateTime(at, SHORT_DATE_TIME)}
                </span>
              </time>
            </span>
            <div className="flex flex-wrap items-center gap-1">
              <Button
                variant="outline"
                size="xs"
                onClick={preview}
                disabled={isLatest || revert.isPending}
              >
                <UndoGlassIcon className="size-4" data-icon="inline-start" />
                {t('revert')}
              </Button>
              <Button
                variant="ghost"
                size="xs"
                aria-pressed={showDiff}
                aria-label={t('compare')}
                disabled={isLatest}
                onClick={() => {
                  setShowDiff((v) => !v)
                }}
              >
                <GitCompareGlassIcon
                  className="size-4 sm:hidden"
                  aria-hidden="true"
                />
                <span className="max-sm:hidden">{t('compare')}</span>
              </Button>
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label={copied ? t('linkCopied') : t('copyLink')}
                title={copied ? t('linkCopied') : t('copyLink')}
                onClick={copyLink}
              >
                <CopyGlassIcon aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="xs"
                disabled={!deployId}
                aria-label={t('jumpToDeploy')}
                onClick={jump}
              >
                <RocketGlassIcon
                  className="size-4 sm:hidden"
                  aria-hidden="true"
                />
                <span className="max-sm:hidden">{t('jumpToDeploy')}</span>
              </Button>
            </div>
          </div>
        </div>
      )}
      {state.isError ? (
        <div className="mt-1.5">
          <InlineError
            message={state.error.message}
            onRetry={() => void state.refetch()}
          />
        </div>
      ) : null}
      {!isLatest && showDiff && !loading ? (
        <div className="mt-2 space-y-2 border-t pt-2" aria-live="polite">
          {state.data ? <Facts state={state.data} /> : null}
          {diff.isError ? (
            <InlineError
              message={diff.error.message}
              onRetry={() => void diff.refetch()}
            />
          ) : (
            <DiffList changes={changes} />
          )}
        </div>
      ) : null}
      <ConfirmDialog
        open={plan !== null}
        onOpenChange={(open) => {
          if (!open) {
            setPlan(null)
            revert.reset()
          }
        }}
        title={t('confirmTitle', { at: formatDateTime(at) })}
        description={t('disclaimer')}
        consequences={plan ? [...plan] : []}
        confirmLabel={t('confirm')}
        pendingLabel={t('pending')}
        pending={revert.isPending}
        confirmDisabled={plan?.[0] === t('none')}
        error={revert.error?.message ?? null}
        onConfirm={() => {
          revert.mutate(
            { t: at, dryRun: false },
            {
              onSuccess: () => {
                setPlan(null)
              },
            },
          )
        }}
      />
    </section>
  )
}

// ref: 8e99c2de5ad9
