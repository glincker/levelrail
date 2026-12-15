import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { RolloutShape } from '../lib/rolloutPresets'

const MAX_CELLS = 12
const CAPACITY_SEGMENTS = 20

function cellCount(replicas: number) {
  return Math.min(MAX_CELLS, Math.max(1, replicas))
}

type CellKind = 'old' | 'new' | 'down' | 'surge'

const CELL: Record<CellKind, string> = {
  old: 'bg-muted-foreground/60',
  new: 'bg-primary',
  down: 'bg-muted',
  surge: 'bg-primary',
}

/** Mid-rollout snapshot: old and new replicas, the ones out of service, and the extra surge. */
export function RolloutPreview({
  shape,
  replicas,
}: {
  shape: RolloutShape
  replicas: number
}) {
  const { t } = useTranslation('deploys', {
    keyPrefix: 'rolloutPolicy.preview',
  })
  const n = cellCount(replicas)
  const scale = n / Math.max(1, replicas)
  const down = Math.min(n, Math.round(shape.unavailable * scale))
  const extra = Math.min(MAX_CELLS, Math.round(shape.surge * scale))
  // The first wave replaces the unavailable slots and the surge ones.
  const fresh = Math.min(n - down, Math.max(1, down + extra))
  const cells: CellKind[] = [
    ...Array.from({ length: down }, () => 'down' as const),
    ...Array.from({ length: fresh }, () => 'new' as const),
    ...Array.from(
      { length: Math.max(0, n - down - fresh) },
      () => 'old' as const,
    ),
    ...Array.from({ length: extra }, () => 'surge' as const),
  ]
  const filled = Math.round((shape.capacityPct / 100) * CAPACITY_SEGMENTS)
  return (
    <div className="space-y-2 rounded-lg bg-muted/50 p-3">
      <p className="text-xs font-medium text-muted-foreground">{t('title')}</p>
      <ul
        className="flex flex-wrap gap-1"
        aria-label={t('cellsLabel', { count: replicas })}
      >
        {cells.map((kind, i) => (
          <li
            key={`${i}-${kind}`}
            title={t(kind)}
            className={cn(
              'size-5 rounded-sm transition-colors duration-300 motion-safe:animate-in motion-safe:zoom-in-75 motion-reduce:transition-none',
              CELL[kind],
            )}
          />
        ))}
      </ul>
      <p className="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
        <span>{t('old')}</span>
        <span>{t('new')}</span>
        <span>{t('down')}</span>
      </p>
      <div
        role="img"
        aria-label={t('capacity', { percent: shape.capacityPct })}
        className="flex gap-0.5"
      >
        {Array.from({ length: CAPACITY_SEGMENTS }, (_, i) => (
          <span
            key={i}
            className={cn(
              'h-2 flex-1 rounded-sm transition-colors duration-300 motion-reduce:transition-none',
              i < filled ? 'bg-primary' : 'bg-muted',
            )}
          />
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        {t('capacity', { percent: shape.capacityPct })}
      </p>
    </div>
  )
}

/** Tiny solid mark for a preset card: surge cells on top, unavailable below. */
export function RolloutPresetMark({ shape }: { shape: RolloutShape }) {
  const filled = Math.round((shape.capacityPct / 100) * 4)
  return (
    <span aria-hidden="true" className="flex gap-0.5">
      {Array.from({ length: 4 }, (_, i) => (
        <span
          key={i}
          className={cn(
            'h-3 w-4 rounded-sm',
            i < filled ? 'bg-primary' : 'bg-muted-foreground/30',
          )}
        />
      ))}
      {shape.surge > 0 ? (
        <span className="h-3 w-2 rounded-sm bg-primary/60" />
      ) : null}
    </span>
  )
}

// ref: 32a8c0e44cd3
