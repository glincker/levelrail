import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CalendarClockGlassIcon } from '@thesvg/ui-react'
import { EmptyNextAction } from '@/components/EmptyNextAction'
import { ImageJobsCard } from '@/components/jobs/ImageJobsCard'
import { SchedulesTimeline } from '@/components/schedules/SchedulesTimeline'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { useScheduleOverview } from '@/queries/schedules'

const CrowdedCard = lazy(() => import('@/components/schedules/CrowdedCard'))

export const Route = createFileRoute('/schedules')({
  component: SchedulesPage,
})

function SchedulesPage() {
  const { t } = useTranslation('schedules')
  const { data, isPending, isError, refetch } = useScheduleOverview()
  return (
    <PageTemplate
      icon={<CalendarClockGlassIcon className="size-6" />}
      title={t('title')}
      description={t('description', { count: data?.days ?? 7 })}
      width="wide"
    >
      <Suspense fallback={null}>
        <CrowdedCard />
      </Suspense>
      {isPending ? (
        <TableSkeleton columnCount={4} />
      ) : isError ? (
        <EmptyState
          kind="error"
          icon={<CalendarClockGlassIcon className="size-6" />}
          title={t('error')}
          action={<Button onClick={() => void refetch()}>{t('retry')}</Button>}
        />
      ) : data.items.length === 0 ? (
        <EmptyState
          icon={<CalendarClockGlassIcon className="size-6" />}
          title={t('emptyTitle')}
          description={t('emptyDescription')}
          action={<EmptyNextAction next="apps" />}
        />
      ) : (
        <SchedulesTimeline data={data} />
      )}
      <ImageJobsCard />
    </PageTemplate>
  )
}

// ref: 876b5d87fb35
