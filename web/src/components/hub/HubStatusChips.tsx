import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { HUB_STATUS_BUCKETS, type HubStatusBucket } from '../../lib/hubView'

interface Chip {
  key: HubStatusBucket | ''
  label: string
  count: number
}

// Counts cover the runs loaded so far, so they say how many the page holds, not the server total.
export function HubStatusChips({
  value,
  counts,
  total,
  onChange,
}: Readonly<{
  value: HubStatusBucket | ''
  counts: Record<HubStatusBucket, number>
  total: number
  onChange: (next: HubStatusBucket | '') => void
}>) {
  const { t } = useTranslation('hub')
  const chips: Chip[] = [
    { key: '', label: t('filters.allStatuses'), count: total },
    ...HUB_STATUS_BUCKETS.filter((b) => counts[b] > 0 || b === value).map(
      (b) => ({ key: b, label: t(`bucket.${b}`), count: counts[b] }),
    ),
  ]
  return (
    <div
      role="group"
      aria-label={t('filters.statusGroup')}
      className="flex flex-wrap items-center gap-1.5"
    >
      {chips.map((c) => (
        <button
          key={c.key || 'all'}
          type="button"
          aria-pressed={value === c.key}
          onClick={() => {
            onChange(c.key)
          }}
          className={cn(
            'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none motion-reduce:transition-none',
            value === c.key
              ? 'border-state-accent bg-state-selected text-foreground'
              : 'border-border text-muted-foreground hover:bg-muted',
          )}
        >
          <span
            aria-hidden="true"
            className={cn(
              'size-1.5 shrink-0 rounded-full bg-state-accent',
              value !== c.key && 'invisible',
            )}
          />
          {c.label}
          <span className="tabular-nums">{c.count}</span>
        </button>
      ))}
    </div>
  )
}
