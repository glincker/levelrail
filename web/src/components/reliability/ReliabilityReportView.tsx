import { useTranslation } from 'react-i18next'
import { ChartColumnGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { SkeletonTile } from '@/components/kit/Skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { useReliabilityReport } from '../../queries/reliabilityReport'
import { ReliabilityOverview } from './ReliabilityOverview'

export function ReliabilityReportView({ days }: { days: number }) {
  const { t } = useTranslation('reliability')
  const { data, error, isPending, refetch } = useReliabilityReport(days)

  if (isPending) return <SkeletonTile className="h-64 w-full" />
  if (!data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (data.apps.length === 0) {
    return (
      <EmptyState
        icon={<ChartColumnGlassIcon size="1.4em" />}
        title={t('empty.title')}
        description={t('empty.description')}
      />
    )
  }
  return <ReliabilityOverview report={data} />
}

// ref: 5272b16acfb7
