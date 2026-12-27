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
  /** Limits the figures to one app; unset shows the whole scope. */
  app?: string
}

export function DeliveryMetricsCard({
  window,
  onWindowChange,
  app,
}: DeliveryMetricsCardProps) {
  const { t } = useTranslation('deploys')
  useEnvironmentScope()
  const { data, isPending, isError } = useDeliveryMetrics(window, app)

  const duration = (seconds: number) =>
    formatDurationMs(seconds * 1000) ?? t('delivery.unknown')

  const metrics: {
    key: 'frequency' | 'leadTime' | 'failureRate' | 'restore'
    icon: typeof ClockGlassIcon
    metric: DeliveryMetric | undefined
    format: (v: number) => string
  }[] = [
    {
      key: 'frequency',
      icon: ActivityGlassIcon,
      metric: data?.deploy_frequency_per_day,
      format: (v) => t('delivery.perDay', { value: v.toFixed(2) }),
    },
    {
      key: 'leadTime',
      icon: ClockGlassIcon,
      metric: data?.lead_time_seconds,
      format: duration,
    },
    {
      key: 'failureRate',
      icon: TriangleAlertGlassIcon,
      metric: data?.change_failure_rate,
      format: (v) => `${(v * 100).toFixed(1)}%`,
    },
    {
      key: 'restore',
      icon: CircleCheckGlassIcon,
      metric: data?.time_to_restore_seconds,
      format: duration,
    },
  ]

  const tiles = metrics.flatMap((m) =>
    m.metric && m.metric.value !== null
      ? [
          {
            key: m.key,
            icon: m.icon,
            value: m.format(m.metric.value),
            hint: t('delivery.samples', { count: m.metric.samples }),
          },
        ]
      : [],
  )
  // Metrics missing for the same reason share one sentence.
  const missing = new Map<string, string[]>()
  for (const m of metrics) {
    const reason =
      m.metric?.value === null ? m.metric.unknown_reason : undefined
    if (!reason) continue
    missing.set(reason, [
      ...(missing.get(reason) ?? []),
      t(`delivery.${m.key}`),
    ])
  }
  const waiting = [...missing]
    .map(
      ([reason, names]) =>
        `${names.join(', ')}: ${t(`delivery.how.${reason}`)}`,
    )
    .join(' ')

  return (
    <Card
      role="region"
      aria-label={t('delivery.title')}
      className="@container gap-2 px-(--card-spacing)"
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
        <>
          {tiles.length > 0 || isPending ? (
            <dl
              aria-busy={isPending}
              className="grid grid-cols-2 gap-2 @2xl:grid-cols-4"
            >
              {tiles.map((item) => (
                <div key={item.key} className="rounded-lg bg-muted/40 p-3">
                  <dt className="flex items-center gap-2 text-xs text-muted-foreground">
                    <item.icon aria-hidden="true" className="size-4" />
                    {t(`delivery.${item.key}`)}
                  </dt>
                  <dd className="text-lg font-semibold">{item.value}</dd>
                  <dd className="text-xs text-muted-foreground">{item.hint}</dd>
                </div>
              ))}
            </dl>
          ) : null}
          {waiting ? (
            <p className="text-xs text-muted-foreground">
              {t('delivery.waiting', { items: waiting })}
            </p>
          ) : null}
        </>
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
