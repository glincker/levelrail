import { Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Grid2x2GlassIcon,
  MoonGlassIcon,
  Rows2GlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import {
  STATUS_BUCKETS,
  type StatusBucket,
  type StatusFilter,
  type ViewMode,
} from '../../lib/appsListView'

const CHIP: Record<StatusBucket, { label: string; dot: string }> = {
  running: { label: 'Running', dot: TONE.success.solid },
  deploying: { label: 'Deploying', dot: TONE.warning.solid },
  failing: { label: 'Failing', dot: TONE.danger.solid },
  stopped: { label: 'Stopped', dot: TONE.neutral.solid },
  asleep: { label: '', dot: TONE.info.solid },
}

// Its own boundary, so a late namespace never blanks the whole chip row.
function AsleepLabel() {
  const { t } = useTranslation('appRows')
  return t('status.asleep')
}

export function AppsStatusChips({
  counts,
  active,
  onChange,
}: {
  // null while the summary loads, so a chip never flashes a false 0.
  counts: Record<StatusBucket, number> | null
  active: StatusFilter
  onChange: (next: StatusFilter) => void
}) {
  // Only fleets that actually have a sleeping app get the extra chip.
  const buckets = STATUS_BUCKETS.filter(
    (b) => b !== 'asleep' || active === b || (counts?.asleep ?? 0) > 0,
  )
  return (
    <div
      role="group"
      aria-label="Filter by status"
      className="flex flex-wrap items-center gap-2"
    >
      {buckets.map((bucket) => {
        const chip = CHIP[bucket]
        const on = active === bucket
        return (
          <button
            key={bucket}
            type="button"
            aria-pressed={on}
            onClick={() => {
              onChange(on ? null : bucket)
            }}
            className={cn(
              'inline-flex shrink-0 items-center gap-1.5 rounded-full border px-3 py-1 pointer-coarse:min-h-10 text-sm outline-none transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) motion-reduce:transition-none',
              on
                ? 'choice-active text-foreground'
                : 'border-border text-muted-foreground hover:bg-muted/60 hover:text-foreground',
              counts?.[bucket] === 0 && !on && 'text-muted-foreground/70',
            )}
          >
            {bucket === 'asleep' ? (
              <MoonGlassIcon
                aria-hidden="true"
                className={cn('size-4', TONE.info.text)}
              />
            ) : (
              <span
                aria-hidden="true"
                className={cn('size-2 rounded-full', chip.dot)}
              />
            )}
            {counts ? (
              <span className="font-medium tabular-nums text-foreground">
                {counts[bucket]}
              </span>
            ) : (
              <span
                aria-hidden="true"
                className="h-3.5 w-4 animate-pulse rounded bg-muted motion-reduce:animate-none"
              />
            )}
            {bucket === 'asleep' ? (
              <Suspense fallback={null}>
                <AsleepLabel />
              </Suspense>
            ) : (
              chip.label
            )}
          </button>
        )
      })}
    </div>
  )
}

export function ViewToggle({
  mode,
  onChange,
}: {
  mode: ViewMode
  onChange: (next: ViewMode) => void
}) {
  const btn = (value: ViewMode, label: string, icon: React.ReactNode) => (
    <button
      type="button"
      aria-label={label}
      aria-pressed={mode === value}
      onClick={() => {
        onChange(value)
      }}
      className={cn(
        'rounded-md p-1.5 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) motion-reduce:transition-none',
        mode === value
          ? 'bg-muted text-foreground'
          : 'text-muted-foreground hover:text-foreground',
      )}
    >
      {icon}
    </button>
  )
  return (
    <div
      role="group"
      aria-label="View mode"
      className="flex items-center gap-0.5 rounded-lg border border-border p-0.5"
    >
      {btn('table', 'Table view', <Rows2GlassIcon className="size-5" />)}
      {btn('grid', 'Card view', <Grid2x2GlassIcon className="size-5" />)}
    </div>
  )
}
