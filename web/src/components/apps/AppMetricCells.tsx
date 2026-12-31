import { useTranslation } from 'react-i18next'
import { RelativeTime, Sparkline, type Tone } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { errorTone, latencyTone } from '../../lib/fleetThresholds'
import type { AppRowMetrics } from './useAppRowMetrics'

const NUM_TONE: Record<Tone, string> = {
  neutral: 'text-muted-foreground',
  success: TONE.success.text,
  warning: TONE.warning.text,
  danger: TONE.danger.text,
  info: TONE.info.text,
  accent: TONE.accent.text,
}

export function TrafficSpark({
  metrics,
  name,
  width = 88,
}: {
  metrics: AppRowMetrics
  name: string
  width?: number
}) {
  const { t } = useTranslation('common')
  if (metrics.loading) {
    return (
      <span
        className="h-4 w-20 animate-pulse motion-reduce:animate-none rounded bg-muted"
        aria-hidden="true"
      />
    )
  }
  if (!metrics.hasTraffic || metrics.spark.length < 2) {
    return (
      <span className="text-xs text-muted-foreground/60">
        {t('appsList.noTraffic')}
      </span>
    )
  }
  return (
    <Sparkline
      values={metrics.spark}
      tone="accent"
      width={width}
      height={24}
      ariaLabel={`Request rate for ${name}, last hour`}
    />
  )
}

export function P95Cell({ metrics }: { metrics: AppRowMetrics }) {
  const { t: tp } = useTranslation('panelCopy')
  if (!metrics.hasTraffic) {
    return <span className="text-xs text-muted-foreground/60">-</span>
  }
  return (
    <span
      title={tp('more.p95')}
      className={cn(
        'text-xs tabular-nums',
        NUM_TONE[latencyTone(metrics.p95Ms)],
      )}
    >
      {Math.round(metrics.p95Ms)} ms
    </span>
  )
}

export function ErrorCell({ metrics }: { metrics: AppRowMetrics }) {
  const { t: tp } = useTranslation('panelCopy')
  if (!metrics.hasTraffic) {
    return <span className="text-xs text-muted-foreground/60">-</span>
  }
  return (
    <span
      title={tp('more.errorRate')}
      className={cn(
        'text-xs tabular-nums',
        NUM_TONE[errorTone(metrics.errorPct)],
      )}
    >
      {metrics.errorPct.toFixed(metrics.errorPct < 10 ? 1 : 0)}%
    </span>
  )
}

export function LastDeployCell({ metrics }: { metrics: AppRowMetrics }) {
  const { t: tp } = useTranslation('panelCopy')
  return metrics.lastDeployAt ? (
    <span className="text-xs text-muted-foreground">
      <RelativeTime at={metrics.lastDeployAt} />
    </span>
  ) : (
    <span className="text-xs text-muted-foreground/60">{tp('more.never')}</span>
  )
}
