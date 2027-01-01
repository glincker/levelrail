import { useTranslation } from 'react-i18next'
import type { ComponentType } from 'react'
import {
  BugGlassIcon,
  CircleXGlassIcon,
  InfoGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from './ui/button'
import {
  LEVEL_BUCKETS,
  type LevelBucket,
  type LevelCounts,
} from '../lib/logLevels'
import { formatCount } from '@/lib/format'

interface LevelMeta {
  label: string
  Icon: ComponentType<{
    className?: string
    'aria-hidden'?: boolean | 'true'
  }> | null
  gutter: string
}

// Row gutter colors sit on the dark log panel. Color is never the only
// signal: every colored row also carries an icon and the level word.
const LEVEL_META: Record<LevelBucket, LevelMeta> = {
  error: {
    label: 'error',
    Icon: CircleXGlassIcon,
    gutter: 'border-red-500 text-red-400',
  },
  warn: {
    label: 'warn',
    Icon: TriangleAlertGlassIcon,
    gutter: 'border-amber-500 text-amber-400',
  },
  info: {
    label: 'info',
    Icon: InfoGlassIcon,
    gutter: 'border-sky-500 text-sky-400',
  },
  debug: {
    label: 'debug',
    Icon: BugGlassIcon,
    gutter: 'border-neutral-600 text-neutral-400',
  },
  none: {
    label: 'no level',
    Icon: null,
    gutter: 'border-transparent text-neutral-600',
  },
}

export function LogLevelChips({
  counts,
  selected,
  onToggle,
}: {
  counts: LevelCounts
  selected: ReadonlySet<LevelBucket>
  onToggle: (bucket: LevelBucket) => void
}) {
  const { t } = useTranslation('observability')
  return (
    <div
      role="group"
      aria-label={t('levelChips.filter')}
      className="flex flex-wrap items-center gap-1.5"
    >
      {LEVEL_BUCKETS.filter((b) => b !== 'none' || counts.none > 0).map(
        (bucket) => {
          const { label, Icon } = LEVEL_META[bucket]
          const active = selected.has(bucket)
          return (
            <Button
              key={bucket}
              type="button"
              size="sm"
              variant={active ? 'default' : 'outline'}
              aria-pressed={active}
              disabled={counts[bucket] === 0 && !active}
              onClick={() => {
                onToggle(bucket)
              }}
            >
              {Icon ? <Icon className="size-4.5" aria-hidden="true" /> : null}
              {bucket === 'none' ? t('levelChips.noLevel') : label}
              <span className="tabular-nums opacity-80">
                {formatCount(counts[bucket])}
              </span>
            </Button>
          )
        },
      )}
    </div>
  )
}

export function LogLevelGutter({
  level,
  bucket,
}: {
  level: string | undefined
  bucket: LevelBucket
}) {
  const { Icon, gutter } = LEVEL_META[bucket]
  return (
    <span
      className={`flex w-16 shrink-0 items-center gap-1 self-stretch border-l-2 pl-1.5 text-[0.65rem] uppercase ${gutter}`}
    >
      {Icon ? <Icon className="size-3.5" aria-hidden="true" /> : null}
      {level ?? ''}
    </span>
  )
}
