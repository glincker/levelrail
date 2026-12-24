import { EmptyState } from '@/components/ui/empty-state'
import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BellRingGlassIcon,
  CircleXGlassIcon,
  FileSearchGlassIcon,
  SparklesGlassIcon,
} from '@thesvg/ui-react'
import { Button } from './ui/button'
import { Skeleton } from './ui/skeleton'
import { TimeRangeControls } from './TimeRangeControls'
import { useLogSignatures } from '../queries/logExplorer'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
  type TimeRangeKey,
} from '../lib/timeRange'
import type { LogSignature } from '../types/logExplorer'
import { formatDateTime } from '@/lib/formatDate'

const DropLineDialog = lazy(() => import('./logPipeline/DropLineDialog'))

const SPARK_W = 96
const SPARK_H = 24

function Sparkline({ buckets, label }: { buckets: number[]; label: string }) {
  const max = Math.max(1, ...buckets)
  const step = buckets.length > 1 ? SPARK_W / (buckets.length - 1) : SPARK_W
  const points = buckets
    .map(
      (v, i) =>
        `${(i * step).toFixed(1)},${(SPARK_H - (v / max) * (SPARK_H - 2) - 1).toFixed(1)}`,
    )
    .join(' ')
  return (
    <svg
      viewBox={`0 0 ${SPARK_W} ${SPARK_H}`}
      className="h-6 w-24 shrink-0 text-destructive"
      role="img"
      aria-label={label}
    >
      <polyline
        points={points}
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinejoin="round"
      />
    </svg>
  )
}

function SignatureRow({
  sig,
  onViewLines,
  onAlert,
  onStopStoring,
}: {
  sig: LogSignature
  onViewLines: (sig: LogSignature) => void
  onAlert: (sig: LogSignature) => void
  onStopStoring: (sig: LogSignature) => void
}) {
  const { t } = useTranslation('observability')
  const { t: tp } = useTranslation('logPipeline')
  return (
    <li className="rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1">
          <p className="font-mono text-sm break-words text-foreground">
            {sig.template}
          </p>
          <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <span className="tabular-nums">
              {t('explorer.occurrences', { count: sig.count })}
            </span>
            <span>
              {t('explorer.firstSeen', {
                time: formatDateTime(new Date(sig.first_seen)),
              })}
            </span>
            <span>
              {t('explorer.lastSeen', {
                time: formatDateTime(new Date(sig.last_seen)),
              })}
            </span>
            {sig.new ? (
              <span className="inline-flex items-center gap-1 rounded bg-tone-warning-soft px-1.5 py-0.5 font-medium text-tone-warning">
                <SparklesGlassIcon className="size-4.5" aria-hidden="true" />
                {t('explorer.newBadge')}
              </span>
            ) : null}
          </p>
        </div>
        <Sparkline
          buckets={sig.buckets}
          label={t('explorer.sparkline', { count: sig.count })}
        />
      </div>
      {sig.sample ? (
        <p className="mt-2 rounded bg-neutral-950 px-2 py-1 font-mono text-xs break-words text-neutral-300">
          {sig.sample}
        </p>
      ) : null}
      <div className="mt-2 flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            onViewLines(sig)
          }}
        >
          <FileSearchGlassIcon className="size-5" aria-hidden="true" />
          {t('explorer.viewLines')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            onAlert(sig)
          }}
        >
          <BellRingGlassIcon className="size-5" aria-hidden="true" />
          {t('explorer.alertOnThis')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            onStopStoring(sig)
          }}
        >
          <CircleXGlassIcon className="size-5" aria-hidden="true" />
          {tp('drop.action')}
        </Button>
      </div>
    </li>
  )
}

// Top error signatures for one app: similar error lines clustered with
// counts, first/last seen and a sparkline. "New" compares against the window
// of equal length just before the selected range.
export function LogSignaturesPanel({
  appName,
  onViewLines,
  onAlert,
}: {
  appName: string
  onViewLines: (sig: LogSignature, range: { from: Date; to: Date }) => void
  onAlert: (sig: LogSignature) => void
}) {
  const { t } = useTranslation('observability')
  const [rangeKey, setRangeKey] = useState<TimeRangeKey>(DEFAULT_TIME_RANGE_KEY)
  const [nonce, setNonce] = useState(0)
  const [onlyNew, setOnlyNew] = useState(false)
  // The app is kept with the pick, so it never carries over to another app.
  const [stopping, setStopping] = useState<{
    app: string
    sig: LogSignature
    range: { from: Date; to: Date }
  } | null>(null)
  const range = useMemo(
    () => resolveTimeRange(rangeKey),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rangeKey, nonce],
  )
  const { data, isLoading, error } = useLogSignatures(appName, {
    from: range.from,
    to: range.to,
    baseline: true,
    limit: 50,
  })
  const shown = (data?.signatures ?? []).filter((s) => !onlyNew || s.new)

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            {t('explorer.title')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('explorer.subtitle')}
          </p>
        </div>
        <TimeRangeControls
          rangeKey={rangeKey}
          onRangeChange={setRangeKey}
          onRefresh={() => {
            setNonce((n) => n + 1)
          }}
        >
          <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <input
              type="checkbox"
              checked={onlyNew}
              onChange={(e) => {
                setOnlyNew(e.target.checked)
              }}
            />
            {t('explorer.onlyNew', { count: data?.new_count ?? 0 })}
          </label>
        </TimeRangeControls>
      </div>

      <div className="mt-3 space-y-2">
        {isLoading ? (
          <Skeleton className="h-24 w-full" />
        ) : error ? (
          <p className="text-sm text-destructive">{error.message}</p>
        ) : shown.length === 0 ? (
          <EmptyState
            kind="no-results"
            icon={<FileSearchGlassIcon className="size-5" aria-hidden="true" />}
            title={onlyNew ? t('explorer.noNew') : t('explorer.empty')}
            description={t('explorer.emptyHint')}
          />
        ) : (
          <ul className="space-y-2">
            {shown.map((sig) => (
              <SignatureRow
                key={sig.id}
                sig={sig}
                onViewLines={(s) => {
                  onViewLines(s, range)
                }}
                onAlert={onAlert}
                onStopStoring={(s) => {
                  setStopping({ app: appName, sig: s, range })
                }}
              />
            ))}
          </ul>
        )}
        {data?.truncated ? (
          <p className="text-xs text-muted-foreground">
            {t('explorer.truncated', { rows: data.max_rows })}
          </p>
        ) : null}
      </div>
      {stopping?.app === appName ? (
        <Suspense fallback={null}>
          <DropLineDialog
            key={stopping.sig.id}
            appName={appName}
            signature={stopping.sig}
            range={stopping.range}
            onClose={() => {
              setStopping(null)
            }}
          />
        </Suspense>
      ) : null}
    </section>
  )
}
