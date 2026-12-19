import { Card } from '@/components/ui/card'
import { NativeSelect } from '@/components/ui/native-select'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  ClockGlassIcon,
  CircleCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { formatDurationMs } from '../../lib/deployDuration'
import {
  DELIVERY_WINDOWS,
  useDeliveryMetrics,
  type DeliveryMetric,
  type DeliveryWindow,
} from '../../queries/deliveryMetrics'
import { formatDate } from '@/lib/formatDate'

export interface DeliveryMetricsCardProps {
  window: DeliveryWindow
  onWindowChange: (next: DeliveryWindow) => void
}

export function DeliveryMetricsCard({
  window,
  onWindowChange,
}: DeliveryMetricsCardProps) {
  const { t } = useTranslation('deploys')
  useEnvironmentScope()
  const { data, isPending, isError } = useDeliveryMetrics(window)

  const tile = (
    metric: DeliveryMetric | undefined,
    format: (v: number) => string,
  ) => {
    if (!metric || metric.value === null) {
      return {
        value: t('delivery.unknown'),
        hint: metric?.unknown_reason
          ? t(`delivery.reason.${metric.unknown_reason}`)
          : undefined,
      }
    }
    return {
      value: format(metric.value),
      hint: t('delivery.samples', { count: metric.samples }),
    }
  }
  const duration = (seconds: number) =>
    formatDurationMs(seconds * 1000) ?? t('delivery.unknown')

  const tiles = [
    {
      key: 'frequency',
      icon: ActivityGlassIcon,
      ...tile(data?.deploy_frequency_per_day, (v) =>
        t('delivery.perDay', { value: v.toFixed(2) }),
      ),
    },
    {
      key: 'leadTime',
      icon: ClockGlassIcon,
      ...tile(data?.lead_time_seconds, duration),
    },
    {
      key: 'failureRate',
      icon: TriangleAlertGlassIcon,
      ...tile(data?.change_failure_rate, (v) => `${(v * 100).toFixed(1)}%`),
    },
    {
      key: 'restore',
      icon: CircleCheckGlassIcon,
      ...tile(data?.time_to_restore_seconds, duration),
    },
  ] as const

  return (
    <Card
      role="region"
      aria-label={t('delivery.title')}
      className="gap-2 px-(--card-spacing)"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium">{t('delivery.title')}</h2>
        <label className="flex items-center gap-2 text-xs">
          {t('delivery.window')}
          <NativeSelect
            value={window}
            onChange={(e) => {
              const next = DELIVERY_WINDOWS.find((w) => w === e.target.value)
              if (next) onWindowChange(next)
            }}
          >
            {DELIVERY_WINDOWS.map((w) => (
              <option key={w} value={w}>
                {t(`delivery.windows.${w}`)}
              </option>
            ))}
          </NativeSelect>
        </label>
      </div>
      {isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('delivery.failed')}
        </p>
      ) : (
        <dl
          aria-busy={isPending}
          className="@container grid grid-cols-2 gap-2 @2xl:grid-cols-4"
        >
          {tiles.map((item) => (
            <div key={item.key} className="rounded-lg bg-muted/40 p-3">
              <dt className="flex items-center gap-2 text-xs text-muted-foreground">
                <item.icon aria-hidden="true" className="size-4" />
                {t(`delivery.${item.key}`)}
              </dt>
              <dd className="text-lg font-semibold">
                {isPending ? '' : item.value}
              </dd>
              <dd className="text-xs text-muted-foreground">{item.hint}</dd>
            </div>
          ))}
        </dl>
      )}
      {data?.truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('delivery.truncated', {
            date: formatDate(new Date(data.covered_since)),
          })}
        </p>
      ) : null}
    </Card>
  )
}

// ref: b44284a91976
