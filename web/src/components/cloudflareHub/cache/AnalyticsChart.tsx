import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import TimeAreaChart from '../../charts/TimeAreaChart'
import { zeroFill } from '../../charts/chartKitModel'
import { chartPalette } from '../../../lib/chartPalette'
import type {
  AnalyticsPoint,
  AnalyticsStep,
} from '../../../queries/cloudflareCache'

const KEYS = ['requests', 'cached_requests'] as const

// Requests against the cached share of them, zero filled across the range.
export default function AnalyticsChart({
  series,
  step,
  range,
}: Readonly<{
  series: AnalyticsPoint[]
  step: AnalyticsStep
  range: { since: string; until: string }
}>) {
  const { t } = useTranslation('cloudflareHub')
  const buckets = useMemo(
    () => zeroFill(series, KEYS, range, step),
    [series, range, step],
  )
  return (
    <TimeAreaChart
      buckets={buckets}
      step={step}
      label={t('cache.chartLabel')}
      series={[
        {
          key: 'requests',
          name: t('cache.requests'),
          color: chartPalette.primary,
        },
        {
          key: 'cached_requests',
          name: t('cache.cachedRequests'),
          color: chartPalette.success,
        },
      ]}
    />
  )
}

// ref: 82dff344f3e6
