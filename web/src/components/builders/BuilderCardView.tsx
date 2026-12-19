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
import { builderState, loadPercent } from '../../lib/builderFormat'
import type { Builder } from '../../queries/builders'

const OS_BRAND: Record<string, string> = {
  darwin: 'apple',
  linux: 'linux',
  windows: 'windows',
}

const RING_TONE = {
  ready: 'success',
  busy: 'accent',
  paused: 'warning',
  pressure: 'warning',
  draining: 'warning',
  offline: 'danger',
} as const

// Pure presentation of one builder: plain props, so a design preview can render it from fixtures.
export function BuilderCardView({
  builder: b,
  tierSlot,
}: Readonly<{ builder: Builder; tierSlot?: ReactNode }>) {
  const { t } = useTranslation('nodes')
  const { t: td } = useTranslation('deploys')
  const brand = OS_BRAND[b.os]
  const tone = TONE[RING_TONE[b.status]]
  const pct = loadPercent(b.slots_used, b.slots_total)
  return (
    <li className="flex h-36 flex-col justify-between gap-2 overflow-hidden rounded-(--glinr-radius-card) bg-card p-3 text-sm shadow-(--glinr-elev-1)">
      <div className="flex items-center gap-3">
        <span
          aria-hidden="true"
          className={cn(
            'grid size-10 shrink-0 place-items-center rounded-full bg-muted ring-1',
            tone.border,
          )}
        >
          {brand && isBrandIconName(brand) ? (
            <BrandIcon name={brand} mono className="size-5" />
          ) : (
            <ServerGlassIcon className="size-5" />
          )}
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Link
            to="/nodes/$id"
            params={{ id: b.id }}
            className="truncate font-medium"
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
      <p className="truncate text-xs text-muted-foreground">
        <span className="sr-only">{t('builders.col.lastBuild')}: </span>
        {b.last_build_at ? (
          <RelativeTime at={b.last_build_at} />
        ) : (
          t('builders.noBuildYet')
        )}
      </p>
    </li>
  )
}
