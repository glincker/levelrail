import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { useNodeCapacityForecast } from '../queries/nodes'
import { useNodeCapacity } from '../queries/nodeCapacity'
import type { CapacityForecastMetric } from '../types/nodeDetail'
import { formatBytes } from '../lib/format'
import { ApiError } from '../lib/apiError'
import { LoadError } from './LoadError'
import { FreeSpaceDialog } from './nodes/FreeSpaceDialog'

// Renders nothing without a growing trend: "capacity looks fine" ages badly.
function ForecastRow({
  kind,
  metric,
  action,
}: Readonly<{
  kind: 'disk' | 'memory'
  metric: CapacityForecastMetric
  action: React.ReactNode
}>) {
  const { t } = useTranslation('nodes', { keyPrefix: 'forecast' })
  const days = metric.days_until_full
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="space-y-0.5">
        <p className="flex items-center gap-2 text-sm font-medium">
          <Badge variant={days <= 7 ? 'destructive' : 'warning'}>
            <TriangleAlertGlassIcon className="size-4" aria-hidden="true" />
            {t(`${kind}Label`)}
          </Badge>
          {days < 1
            ? t(`${kind}Soon`)
            : t(`${kind}Full`, { count: Math.round(days) })}
        </p>
        <p className="text-xs text-muted-foreground tabular-nums">
          {t('usage', {
            used: formatBytes(metric.current_used_bytes),
            total: formatBytes(metric.total_bytes),
            rate: formatBytes(metric.slope_bytes_per_day),
          })}
        </p>
      </div>
      {action}
    </div>
  )
}

function FreeDisk({ nodeId }: Readonly<{ nodeId: string }>) {
  const { data } = useNodeCapacity(nodeId)
  return data?.cleanup_supported ? <FreeSpaceDialog nodeId={nodeId} /> : null
}

export function NodeCapacityForecastCard({
  nodeId,
}: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('nodes', { keyPrefix: 'forecast' })
  const { data, isPending, error, refetch } = useNodeCapacityForecast(nodeId)

  if (
    error &&
    !data &&
    !(error instanceof ApiError && [401, 403, 501].includes(error.status))
  ) {
    return (
      <LoadError
        title={t('title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }

  if (isPending || !data || (!data.disk && !data.memory)) {
    return null
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {data.disk ? (
          <ForecastRow
            kind="disk"
            metric={data.disk}
            action={<FreeDisk nodeId={nodeId} />}
          />
        ) : null}
        {data.memory ? (
          <ForecastRow
            kind="memory"
            metric={data.memory}
            action={
              <Link
                to="/resource-advisor"
                className={buttonVariants({ variant: 'outline', size: 'sm' })}
              >
                {t('reviewMemory')}
              </Link>
            }
          />
        ) : null}
        <p className="text-xs text-muted-foreground">{t('note')}</p>
      </CardContent>
    </Card>
  )
}
