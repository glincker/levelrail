import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { formatMs, formatPercent } from '@/lib/deployEvents'
import { formatBytes } from '@/lib/format'
import { formatNumber } from '@/lib/formatDate'
import { useDeployAttempts } from '../../queries/deployAttempts'
import { useDeployImpact } from '../../queries/deployImpact'
import type {
  DeployImpactReason,
  DeployImpactSide,
  DeployImpactVerdict,
} from '../../types/deployImpact'

const RollbackQuickDialog = lazy(
  () => import('../overview/RollbackQuickDialog'),
)

const VERDICT_TONE: Record<DeployImpactVerdict, string> = {
  worse: 'text-tone-warning',
  ok: 'text-tone-success',
  not_enough_data: 'text-muted-foreground',
}

const ROWS: {
  key: 'requests' | 'errors' | 'p95' | 'cpu' | 'memory'
  value: (side: DeployImpactSide) => number | null
  format: (value: number) => string
  reason?: DeployImpactReason
}[] = [
  { key: 'requests', value: (s) => s.requests, format: formatNumber },
  {
    key: 'errors',
    value: (s) => s.error_rate_5xx,
    format: formatPercent,
    reason: 'errors',
  },
  { key: 'p95', value: (s) => s.p95_ms, format: formatMs, reason: 'latency' },
  {
    key: 'cpu',
    value: (s) => s.cpu_percent,
    format: (v) => `${v.toFixed(1)}%`,
    reason: 'cpu',
  },
  {
    key: 'memory',
    value: (s) => s.memory_bytes,
    format: formatBytes,
    reason: 'memory',
  },
]

/** Says whether this deploy made the app worse, with a way back if it did. */
export function DeployImpactCard({
  appName,
  deployId,
}: Readonly<{ appName: string; deployId: string }>) {
  const { t } = useTranslation('deployChanges')
  const { data, error } = useDeployImpact(appName, deployId)
  const { data: attempts } = useDeployAttempts(appName)
  const [confirming, setConfirming] = useState(false)
  if (error)
    return (
      <p className="text-xs wrap-anywhere text-muted-foreground">
        {t('impact.title')}: {error.message}
      </p>
    )
  if (!data?.before || !data.after) return null
  const { before, after } = data
  const target =
    data.verdict === 'worse'
      ? attempts.find((a) => a.id === data.rollback_deploy_id)
      : undefined
  const show = (value: number | null, format: (v: number) => string) =>
    value === null ? t('impact.notMeasured') : format(value)
  return (
    <section
      aria-label={t('impact.title')}
      className="space-y-2 rounded-xl border border-border px-3 py-2"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {t('impact.title')}
        </h3>
        {target ? (
          <Button
            size="sm"
            variant="outline"
            onClick={() => setConfirming(true)}
          >
            {t('impact.rollback')}
          </Button>
        ) : null}
      </div>
      <p className={`text-sm font-medium ${VERDICT_TONE[data.verdict]}`}>
        {t(`impact.verdict.${data.verdict}`)}
        {data.reasons.length > 0
          ? ` ${data.reasons.map((r) => t(`impact.reason.${r}`)).join(', ')}`
          : ''}
      </p>
      <div className="overflow-x-auto">
        <table className="w-full text-left text-sm tabular-nums">
          <thead className="text-xs text-muted-foreground">
            <tr>
              <th className="font-normal">{t('impact.measure')}</th>
              <th className="font-normal">{t('impact.before')}</th>
              <th className="font-normal">{t('impact.after')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border/60">
            {ROWS.map((row) => (
              <tr key={row.key}>
                <th scope="row" className="py-1 font-normal">
                  {t(`impact.metric.${row.key}`)}
                </th>
                <td>{show(row.value(before), row.format)}</td>
                <td
                  className={
                    row.reason && data.reasons.includes(row.reason)
                      ? 'font-medium text-tone-warning'
                      : undefined
                  }
                >
                  {show(row.value(after), row.format)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-muted-foreground">
        {data.complete
          ? t('impact.window', {
              value: Math.round(data.window_seconds / 60),
            })
          : t('impact.filling')}
      </p>
      {confirming && target ? (
        <Suspense fallback={null}>
          <RollbackQuickDialog
            appName={appName}
            attempt={target}
            onClose={() => setConfirming(false)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: 607c3ec1ca67
