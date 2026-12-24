import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { CPHealth } from '../../../queries/controlPlaneHealth'
import { formatCpuPercent } from '../../../lib/cpuAlerts'

const MIB = 1 << 20

function Metric({
  label,
  value,
  hint,
}: Readonly<{ label: string; value: string; hint?: string }>) {
  return (
    <div className="space-y-0.5">
      <p className="text-sm text-muted-foreground">{label}</p>
      <p className="text-lg font-medium tabular-nums">{value}</p>
      {hint ? <p className="text-sm text-muted-foreground">{hint}</p> : null}
    </div>
  )
}

/** HealthRuntime holds the secondary process readings and the background loops. */
export function HealthRuntime({ h }: Readonly<{ h: CPHealth }>) {
  const { t } = useTranslation('settings', { keyPrefix: 'controlPlaneHealth' })
  const loops = h.footprint.loops ?? []
  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle>{t('metricsTitle')}</CardTitle>
        </CardHeader>
        <CardContent className="grid grid-cols-2 gap-5 md:grid-cols-4">
          <Metric
            label={t('metrics.goroutines')}
            value={String(h.runtime.goroutines)}
          />
          <Metric
            label={t('metrics.heap')}
            value={`${Math.round(h.runtime.heap_bytes / MIB)} MiB`}
          />
          <Metric
            label={t('metrics.dbQueue')}
            value={String(h.db.wait_count)}
            hint={t('metrics.dbQueueHint', { ms: Math.round(h.db.wait_ms) })}
          />
          <Metric
            label={t('metrics.readQueue')}
            value={h.db.read_pool_enabled ? String(h.db.read_wait_count) : '-'}
            hint={
              h.db.read_pool_enabled
                ? t('metrics.readQueueHint', {
                    ms: Math.round(h.db.read_wait_ms),
                    inUse: h.db.read_in_use,
                    size: h.db.read_pool_size,
                  })
                : t('metrics.readPoolDisabled')
            }
          />
          <Metric
            label={t('metrics.wal')}
            value={`${Math.round(h.db.wal_bytes / MIB)} MiB`}
            hint={t('metrics.walHint', {
              size: Math.round(h.db.db_bytes / MIB),
            })}
          />
          {h.reconcile.queue && (
            <Metric
              label={t('metrics.reconcileQueue')}
              value={t('metrics.reconcileQueueValue', {
                inFlight: h.reconcile.queue.in_flight,
                workers: h.reconcile.queue.workers,
              })}
              hint={t('metrics.reconcileQueueHint', {
                depth: h.reconcile.queue.queue_depth,
                wait: h.reconcile.queue.oldest_wait_seconds.toFixed(1),
              })}
            />
          )}
          <Metric
            label={t('metrics.eventLag')}
            value={`${h.reconcile.lag_seconds.toFixed(0)} s`}
          />
          <Metric
            label={t('metrics.threads')}
            value={String(h.footprint.threads)}
          />
          <Metric
            label={t('metrics.cpu')}
            value={formatCpuPercent(h.footprint.cpu_percent)}
          />
          <Metric
            label={t('metrics.telemetry')}
            value={`${Math.round(h.footprint.telemetry_bytes / MIB)} MiB`}
          />
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('loops.title')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {loops.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('loops.empty')}</p>
          ) : (
            loops.map((l) => (
              <div
                key={l.name}
                className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-sm"
              >
                <span className="font-medium">{l.name}</span>
                <span className="text-muted-foreground tabular-nums">
                  {t('loops.row', {
                    every: Math.round(l.interval_seconds),
                    runs: l.runs,
                    ms: l.last_duration_ms.toFixed(1),
                    cost: l.cost_percent.toFixed(3),
                  })}
                </span>
                {l.last_error ? (
                  <Badge variant="warning">{l.last_error}</Badge>
                ) : null}
              </div>
            ))
          )}
        </CardContent>
      </Card>
    </>
  )
}

// ref: ccad81e0873f
