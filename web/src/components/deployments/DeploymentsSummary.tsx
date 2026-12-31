import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DisclosurePanel,
  useDisclosure,
} from '@/components/ui/inline-disclosure'
import { cn } from '@/lib/utils'
import { formatDurationMs } from '../../lib/deployDuration'
import { formatFailureRate } from '../../lib/deploymentPresentation'
import type { DeploymentsSummary as Summary } from '../../types/deployment'
import { DeploysPerDay } from './DeploysPerDay'

export interface DeploymentsSummaryProps {
  summary: Summary | undefined
  loading: boolean
  failed: boolean
  onNeedsAttention: () => void
  onDay?: (since: string, until: string) => void
  /** Leads the row, such as the view switch. */
  lead?: ReactNode
  /** Extra metrics shown inside the disclosure. */
  metrics?: ReactNode
}

export function DeploymentsSummary({
  summary,
  loading,
  failed,
  onNeedsAttention,
  onDay,
  lead,
  metrics,
}: DeploymentsSummaryProps) {
  const { t } = useTranslation('deploys')
  const panelId = useId()
  const { open, toggle } = useDisclosure(false, 'deployments-metrics')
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
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
        {lead}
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
          {median === null
            ? null
            : item(
                t('summary.medianDuration'),
                t('summary.medianDurationTip'),
                formatDurationMs(median) ?? na,
              )}
          {item(t('summary.deploys14'), t('summary.deploys14Tip'), total14)}
        </dl>
        {metrics ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="ml-auto"
            aria-expanded={open}
            aria-controls={panelId}
            onClick={toggle}
          >
            {t('summary.metrics')}
            <ChevronDownGlassIcon
              aria-hidden="true"
              className={cn(
                'size-4 transition-transform motion-reduce:transition-none',
                open && 'rotate-180',
              )}
            />
          </Button>
        ) : null}
      </div>
      {s && onDay ? <DeploysPerDay days={s.per_day} onDay={onDay} /> : null}
      {metrics ? (
        <DisclosurePanel id={panelId} open={open}>
          {metrics}
        </DisclosurePanel>
      ) : null}
    </section>
  )
}
