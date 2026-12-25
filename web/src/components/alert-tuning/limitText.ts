import { useTranslation } from 'react-i18next'
import { formatMetricValue } from '@/lib/metricChart'
import type { RuleLimit, TuningChange, TuningRow } from '@/queries/alertTuning'

/** formatReading shows a metric value in its own unit. */
export function formatReading(
  metric: string | undefined,
  value: number,
): string {
  if (metric === 'cpu_percent') return formatMetricValue('cpu', value)
  if (metric?.endsWith('_bytes')) return formatMetricValue('bytes', value)
  if (metric?.endsWith('_seconds')) return formatMetricValue('seconds', value)
  return String(value)
}

/** shortWait turns the server's "5m0s" into "5m". */
function shortWait(raw: string | undefined): string {
  return (raw ?? '').replace(/m0s$/, 'm').replace(/h0m$/, 'h')
}

/** useLimitText words a limit such as "> 80% for 5m". */
export function useLimitText() {
  const { t } = useTranslation('alertTuning')
  return (
    row: Pick<TuningRow, 'comparator' | 'metric'>,
    limit: RuleLimit | undefined,
  ): string => {
    if (!limit) return ''
    const text =
      `${row.comparator ?? ''} ${formatReading(row.metric, limit.threshold)}`.trim()
    const wait = shortWait(limit.for_duration)
    return wait === '' || wait === '0s'
      ? text
      : t('limitFor', { limit: text, wait })
  }
}

/** limitChange is the request for a row's suggestion, bound to the limit that is on screen. */
export function limitChange(row: TuningRow): TuningChange | null {
  if (!row.suggestion || !row.current || !row.actions.includes('set_limit'))
    return null
  const { threshold, for_duration } = row.suggestion
  return {
    rule_id: row.rule_id,
    action: 'set_limit',
    old: row.current,
    new: { threshold, for_duration },
  }
}

// ref: 74fe3199c4dd
