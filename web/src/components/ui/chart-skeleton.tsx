import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Skeleton } from './skeleton'

// Static bar heights keep the shape stable between renders (no random jitter).
const BAR_HEIGHTS = [
  'h-2/5',
  'h-3/5',
  'h-1/2',
  'h-4/5',
  'h-3/5',
  'h-2/3',
  'h-1/2',
  'h-3/4',
  'h-2/5',
  'h-3/5',
  'h-4/5',
  'h-1/2',
]

type ChartSkeletonProps = {
  /** Tailwind height class, must match the final chart so nothing shifts. */
  height?: string
  className?: string
}

// Reserves a chart's final box (plot area plus axis band) while its code loads.
export function ChartSkeleton({
  height = 'h-56',
  className,
}: ChartSkeletonProps) {
  const { t } = useTranslation('common')
  return (
    <div
      role="status"
      aria-busy="true"
      data-slot="chart-skeleton"
      className={cn('flex flex-col gap-1', height, className)}
    >
      <span className="sr-only">{t('cardSkeleton.loading')}</span>
      <div aria-hidden="true" className="flex min-h-0 flex-1 items-end gap-1">
        {BAR_HEIGHTS.map((h, i) => (
          <Skeleton key={i} decorative className={cn('flex-1', h)} />
        ))}
      </div>
      <Skeleton decorative className="h-3 w-full" />
    </div>
  )
}

// ref: 4bb24d83e032
