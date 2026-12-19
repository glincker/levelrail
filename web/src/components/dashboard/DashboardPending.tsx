import { useTranslation } from 'react-i18next'
import { Skeleton } from '@/components/ui/skeleton'
import { SlowLoadHint } from '@/components/ui/slow-load-hint'

/** Same order and heights as the loaded board: KPI row, status strip, then a card pair. */
export function DashboardPending() {
  const { t } = useTranslation('common')
  return (
    <div className="space-y-4">
      <div
        role="status"
        aria-busy="true"
        aria-label={t('pageLoading.label')}
        className="flex flex-col gap-4"
      >
        <div className="@container" aria-hidden="true">
          <div className="grid grid-cols-2 gap-2 @2xl:grid-cols-3 @5xl:grid-cols-5 [&>:last-child:nth-child(odd)]:col-span-2 @2xl:[&>:last-child:nth-child(odd)]:col-span-1">
            {Array.from({ length: 5 }, (_, i) => (
              <Skeleton key={i} className="h-15 rounded-xl" />
            ))}
          </div>
        </div>
        <Skeleton aria-hidden="true" className="h-9 w-full rounded-xl" />
        <div className="@container" aria-hidden="true">
          <div className="grid gap-4 @4xl:grid-cols-2">
            <Skeleton className="h-40 w-full rounded-xl" />
            <Skeleton className="h-40 w-full rounded-xl" />
          </div>
        </div>
      </div>
      <SlowLoadHint />
    </div>
  )
}
