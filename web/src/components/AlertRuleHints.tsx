import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  alertRuleFormSchema,
  type AlertRuleFormInput,
} from '@/lib/alertRuleForm'
import { labelOf } from '@/lib/labelOf'
import { formatDuration, parseGoDuration } from '../lib/goDuration'
import { formatMetricValue } from '../lib/metricChart'
import { resolveTimeRange } from '../lib/timeRange'
import { usageStats } from '../lib/usageStats'
import { useMetricSeries } from '../queries/metrics'
import type { Comparator } from '../types/alerts'
import type { MetricName } from '../types/metrics'
import { METRIC_NAME_LABEL, METRIC_UNITS } from './metricName'
import { CHANNEL_KIND_LABEL } from './notificationChannelKind'

const USAGE_METRICS: MetricName[] = ['cpu_percent', 'memory_usage_bytes']

export function AlertUsageSuggestion({
  appName,
  metric,
  comparator,
  autoFill,
  onFill,
}: {
  appName: string
  metric: string | undefined
  comparator: Comparator
  autoFill: boolean
  /** typed marks a clicked value, which later lookups must not replace. */
  onFill: (value: number, typed: boolean) => void
}) {
  const usage = USAGE_METRICS.find((m) => m === metric)
  if (!usage || !comparator.startsWith('>')) return null
  return (
    <Suggestion
      key={usage}
      appName={appName}
      metric={usage}
      autoFill={autoFill}
      onFill={onFill}
    />
  )
}

function Suggestion({
  appName,
  metric,
  autoFill,
  onFill,
}: {
  appName: string
  metric: MetricName
  autoFill: boolean
  onFill: (value: number, typed: boolean) => void
}) {
  const { t } = useTranslation('alertUi')
  const [range] = useState(() => resolveTimeRange('7d'))
  const query = useMetricSeries(appName, metric, range)
  const stats = query.data ? usageStats(query.data.points ?? []) : null
  const suggested = stats?.suggested
  const filled = useRef<number | undefined>(undefined)

  useEffect(() => {
    if (!autoFill || suggested === undefined) return
    // Once per reading, so a re-render never fights the form.
    if (filled.current === suggested) return
    filled.current = suggested
    onFill(suggested, false)
  }, [autoFill, suggested, onFill])

  if (!query.data) return null
  if (!stats) {
    return (
      <p className="text-xs text-muted-foreground">{t('usage.tooLittle')}</p>
    )
  }
  const unit = METRIC_UNITS[metric] ?? 'count'
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <p className="text-xs text-muted-foreground">
        {t('usage.line', {
          usual: formatMetricValue(unit, stats.usual),
          peak: formatMetricValue(unit, stats.peak),
          suggested: formatMetricValue(unit, stats.suggested),
        })}
      </p>
      <Button
        type="button"
        size="xs"
        variant="outline"
        onClick={() => {
          onFill(stats.suggested, true)
        }}
      >
        {t('usage.use')}
      </Button>
    </div>
  )
}

/** One sentence on what the rule will send; hidden while the form is invalid. */
export function AlertOutcomeLine({
  appName,
  values,
  channel,
}: {
  appName: string
  values: AlertRuleFormInput
  channel?: { name: string; kind: string }
}) {
  const { t, i18n } = useTranslation('alertUi')
  if (!alertRuleFormSchema.safeParse(values).success) return null

  const duration = (raw: string) => {
    const ms = parseGoDuration(raw)
    return ms ? formatDuration(ms, i18n.language) : ''
  }
  let when: string
  if (values.kind === 'threshold') {
    const metric = values.metric as MetricName
    if (!(metric in METRIC_NAME_LABEL) || values.threshold === '') return null
    const held = duration(values.forDuration)
    when = t(
      `outcome.${values.comparator.startsWith('>') ? 'above' : 'below'}`,
      {
        app: appName,
        metric: METRIC_NAME_LABEL[metric],
        value: formatMetricValue(
          METRIC_UNITS[metric] ?? 'count',
          Number(values.threshold),
        ),
      },
    )
    if (held) when = t('outcome.held', { when, duration: held })
  } else if (values.kind === 'crashloop') {
    when = t('outcome.crashloop', {
      app: appName,
      count: Number(values.restartCountThreshold),
      window: duration(values.restartWindow) || values.restartWindow,
    })
  } else {
    when = t('outcome.other')
  }

  const text = !values.enabled
    ? t('outcome.disabled')
    : channel
      ? t('outcome.message', {
          channel: `${labelOf(CHANNEL_KIND_LABEL, channel.kind)} ${channel.name}`,
          when,
        })
      : t('outcome.noChannel', { when })
  return <p className="text-sm wrap-anywhere text-foreground">{text}</p>
}

// ref: 774e51b68fd8
