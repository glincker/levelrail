import { useTranslation } from 'react-i18next'
import { FillBar, type Tone } from '@/components/kit'
import type { CPHealth } from '../../../queries/controlPlaneHealth'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'

const MIB = 1 << 20

interface Vital {
  id: string
  label: string
  value: string
  sub?: string
  /** Percentage of a server-reported cap; omitted when there is none. */
  fill?: number
  findings: string[]
}

/** HealthVitals shows the four readings that decide the state, toned by the server's findings. */
export function HealthVitals({ h }: Readonly<{ h: CPHealth }>) {
  const { t } = useTranslation('settings', {
    keyPrefix: 'controlPlaneHealth.metrics',
  })
  const limit = h.footprint.memory_limit.limit_bytes
  const rss = h.footprint.rss_bytes
  const vitals: Vital[] = [
    {
      id: 'db',
      label: t('dbLatency'),
      value: `${h.db.p95_ms.toFixed(1)} ms`,
      sub: t('dbLatencyHint', {
        p50: h.db.p50_ms.toFixed(1),
        p99: h.db.p99_ms.toFixed(1),
      }),
      findings: ['db_latency', 'db_queue'],
    },
    {
      id: 'memory',
      label: t('rss'),
      value: `${Math.round(rss / MIB)} MiB`,
      sub:
        limit > 0
          ? t('rssHint', { limit: Math.round(limit / MIB) })
          : t('rssNoLimit'),
      fill: limit > 0 ? (rss / limit) * 100 : undefined,
      findings: ['rss', 'heap'],
    },
    {
      id: 'streams',
      label: t('streams'),
      value: `${h.streams.active} / ${h.streams.cap}`,
      fill:
        h.streams.cap > 0
          ? (h.streams.active / h.streams.cap) * 100
          : undefined,
      findings: ['streams'],
    },
    {
      id: 'reconcile',
      label: t('reconcile'),
      value: `${h.reconcile.last_pass_ms.toFixed(0)} ms`,
      sub: t('reconcileHint', {
        n: h.reconcile.controllers,
        p95: h.reconcile.p95_ms.toFixed(0),
      }),
      findings: [
        'reconcile_pass',
        'event_lag',
        'reconciler_lagging',
        'reconcile_breakers',
        'reconcile_storm',
      ],
    },
  ]
  return (
    <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {vitals.map((v) => {
        const hit = (h.findings ?? []).find((f) => v.findings.includes(f.id))
        const tone: Tone = hit
          ? hit.severity === 'crit'
            ? 'danger'
            : 'warning'
          : 'success'
        return (
          <div
            key={v.id}
            data-tone={tone}
            className={cn(
              'space-y-1.5 rounded-lg border p-3',
              hit
                ? [TONE[tone].border, TONE[tone].soft]
                : 'border-border bg-muted/30',
            )}
          >
            <dt className="text-sm text-muted-foreground">{v.label}</dt>
            <dd className="space-y-1.5">
              <p className="text-2xl font-semibold tabular-nums">{v.value}</p>
              {v.fill !== undefined ? (
                <FillBar value={v.fill} label={v.label} tone={tone} />
              ) : null}
              {v.sub ? (
                <p className="text-sm text-muted-foreground">{v.sub}</p>
              ) : null}
            </dd>
          </div>
        )
      })}
    </dl>
  )
}

// ref: ee431ec8eeee
