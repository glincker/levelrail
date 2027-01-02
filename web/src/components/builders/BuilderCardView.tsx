import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { Progress } from '@/components/ui/progress'
import { StatusBadge } from '@/components/ui/status-badge'
import { RelativeTime } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import {
  builderState,
  isBuilderPressure,
  loadPercent,
  pressureTone,
} from '../../lib/builderFormat'
import type { Builder } from '../../queries/builders'

const OS_BRAND: Record<string, string> = {
  darwin: 'apple',
  linux: 'linux',
  windows: 'windows',
}

// Literal classes so Tailwind sees each status ring.
const RING_CLASS = {
  ready: 'ring-tone-success-border',
  busy: 'ring-tone-accent-border',
  paused: 'ring-tone-warning-border',
  pressure: 'ring-tone-warning-border',
  draining: 'ring-tone-warning-border',
  offline: 'ring-tone-danger-border',
} as const

export function PressureDot({ pressure }: Readonly<{ pressure: string }>) {
  const { t } = useTranslation('nodes')
  const key = isBuilderPressure(pressure) ? pressure : 'unknown'
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1',
        TONE[pressureTone(key)].text,
      )}
    >
      <span
        aria-hidden="true"
        className={cn('size-1.5 rounded-full', TONE[pressureTone(key)].solid)}
      />
      {t('builders.pressure.label', { level: t(`builders.pressure.${key}`) })}
    </span>
  )
}

// Pure presentation of one builder: plain props, so a design preview can render it from fixtures.
export function BuilderCardView({
  builder: b,
  tierSlot,
}: Readonly<{ builder: Builder; tierSlot?: ReactNode }>) {
  const { t } = useTranslation('nodes')
  const { t: td } = useTranslation('deploys')
  const brand = OS_BRAND[b.os]
  const pct = loadPercent(b.slots_used, b.slots_total)
  return (
    <li className="flex h-36 flex-col justify-between gap-2 overflow-hidden rounded-(--glinr-radius-card) bg-card p-3 text-sm shadow-(--glinr-elev-1)">
      <div className="flex items-center gap-3">
        <span
          className={cn(
            'grid size-10 shrink-0 place-items-center rounded-full bg-muted ring-1',
            RING_CLASS[b.status],
          )}
        >
          <span className="sr-only">{b.os}</span>
          {brand && isBrandIconName(brand) ? (
            <BrandIcon
              name={brand}
              mono
              aria-hidden="true"
              className="size-5"
            />
          ) : (
            <ServerGlassIcon className="size-5" />
          )}
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Link
            to="/nodes/$id"
            params={{ id: b.id }}
            className="truncate font-medium max-sm:-my-1.5 max-sm:min-h-8 max-sm:py-1.5"
          >
            {b.name}
          </Link>
          <StatusBadge
            form="dot"
            state={builderState(b.status)}
            label={t(`builders.status.${b.status}`, {
              defaultValue: td(`runners.status.${b.status}`, {
                defaultValue: b.status,
              }),
            })}
          />
        </div>
        {b.recent_failed > 0 ? (
          <Badge variant="warning">
            {t('builders.recentFailed', { count: b.recent_failed })}
          </Badge>
        ) : null}
        {b.arch ? <Badge variant="muted">{b.arch}</Badge> : null}
      </div>
      <div className="flex items-center gap-3">
        <div className="flex min-w-0 flex-1 items-center gap-2 text-xs text-muted-foreground tabular-nums">
          <Progress
            value={pct}
            aria-label={t('builders.load', {
              used: b.slots_used,
              total: b.slots_total,
            })}
            className="w-full max-w-24"
          />
          <span className="whitespace-nowrap">
            {t('builders.buildsNow', {
              used: b.slots_used,
              total: b.slots_total,
            })}
          </span>
        </div>
        {tierSlot}
      </div>
      <p className="flex items-center justify-between gap-2 truncate text-xs text-muted-foreground">
        <span className="truncate">
          <span className="sr-only">{t('builders.col.lastBuild')}: </span>
          {b.last_build_at ? (
            <RelativeTime at={b.last_build_at} />
          ) : (
            t('builders.noBuildYet')
          )}
        </span>
        {b.pressure !== 'unknown' ? (
          <PressureDot pressure={b.pressure} />
        ) : null}
      </p>
    </li>
  )
}

// ref: 8683b15e58f2
