import { useTranslation } from 'react-i18next'
import type { ReactNode } from 'react'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { cn } from '@/lib/utils'
import { formatDurationMs } from '../../lib/deployDuration'
import { formatFailureRate } from '../../lib/deploymentPresentation'
import type { DeploymentsSummary as Summary } from '../../types/deployment'

export interface DeploymentsSummaryProps {
  summary: Summary | undefined
  loading: boolean
  failed: boolean
  onNeedsAttention: () => void
  /** Extra metrics shown inside the disclosure. */
  metrics?: ReactNode
}

export function DeploymentsSummary({
  summary,
  loading,
  failed,
  onNeedsAttention,
  metrics,
}: DeploymentsSummaryProps) {
  const { t } = useTranslation('deploys')
  const na = t('summary.na')
  const naTip = t('summary.unavailableTip')
  const unavailable = failed && !summary
  const s = summary
  const median = s?.duration.median_ms ?? null
  const attention = s?.needs_attention ?? 0
  const total14 = s ? s.per_day.reduce((a, d) => a + d.total, 0) : 0
  const queued = s?.counts.queued ?? 0
  const show = (v: ReactNode) => (loading ? '...' : unavailable ? na : v)

  const item = (label: string, tip: string, value: ReactNode, tone = '') => (
    <div
      className="flex items-baseline gap-1.5"
      title={unavailable ? naTip : tip}
    >
      <dt className="text-muted-foreground">{label}</dt>
      <dd className={cn('font-semibold tabular-nums', tone)}>{show(value)}</dd>
    </div>
  )

  return (
    <section aria-label={t('summary.label')} className="flex flex-col gap-2">
      <dl className="flex flex-wrap items-baseline gap-x-5 gap-y-1 text-sm">
        {item(
          t('summary.inProgress'),
          t('summary.inProgressTip', { queued }),
          s?.in_progress ?? 0,
        )}
        {item(
          t('summary.needsAttention'),
          t('summary.needsAttentionTip'),
          attention > 0 ? (
            <button
              type="button"
              onClick={onNeedsAttention}
              className="rounded-sm underline underline-offset-2 outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {attention}
            </button>
          ) : (
            0
          ),
          attention > 0 ? 'text-tone-warning' : '',
        )}
        {item(
          t('summary.failureRate'),
          t('summary.failureRateTip'),
          formatFailureRate(s?.failure_rate_24h ?? null),
        )}
      </dl>
      <InlineDisclosure
        summary={t('summary.metrics')}
        persistKey="deployments-metrics"
      >
        <div className="flex flex-col gap-3">
          <dl className="flex flex-wrap items-baseline gap-x-5 gap-y-1 text-sm">
            {item(
              t('summary.medianDuration'),
              t('summary.medianDurationTip'),
              median === null ? na : (formatDurationMs(median) ?? na),
            )}
            {item(t('summary.deploys14'), t('summary.deploys14Tip'), total14)}
          </dl>
          {metrics}
        </div>
      </InlineDisclosure>
    </section>
  )
}
