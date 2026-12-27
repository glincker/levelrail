import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { StatusShape } from '@/components/kit/StatusShape'
import { newestFirst, recentStats } from '@/lib/monitorHistory'
import { formatAbsoluteTime } from '@/lib/relativeTime'
import { useMonitorResults } from '../../queries/monitors'
import type { Monitor, MonitorResult } from '../../types/monitor'

const BAR = 6
const HEIGHT = 40

// SVG attributes carry the bar heights, so no inline styles are needed.
function LatencyBars({ rows }: { rows: MonitorResult[] }) {
  const { t } = useTranslation('monitors')
  const max = Math.max(1, ...rows.map((r) => r.latency_ms))
  const oldestFirst = [...rows].reverse()
  return (
    <svg
      role="img"
      aria-label={t('history.chart', { max })}
      viewBox={`0 0 ${String(rows.length * BAR)} ${String(HEIGHT)}`}
      preserveAspectRatio="none"
      className="h-10 w-full"
    >
      {oldestFirst.map((r, i) => {
        const h = r.ok ? Math.max(2, (r.latency_ms / max) * HEIGHT) : HEIGHT
        return (
          <rect
            key={`${String(r.at)}-${String(i)}`}
            x={i * BAR}
            y={HEIGHT - h}
            width={BAR - 1}
            height={h}
            className={r.ok ? 'fill-primary/60' : 'fill-destructive'}
          />
        )
      })}
    </svg>
  )
}

function HistoryBody({ monitor }: { monitor: Monitor }) {
  const { t } = useTranslation('monitors')
  const { t: tCommon } = useTranslation('common')
  const { data, isPending, error, refetch } = useMonitorResults(monitor.id)
  if (isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('history.loading')}
      </p>
    )
  }
  if (error) {
    return (
      <div className="space-y-2">
        <p role="alert" className="text-sm text-destructive">
          {t('history.error', { message: error.message })}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void refetch()}
        >
          {tCommon('routeError.unreachable.retry')}
        </Button>
      </div>
    )
  }
  const rows = newestFirst(data)
  if (rows.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('history.empty')}</p>
  }
  const stats = recentStats(rows)
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        {t('history.summary', {
          total: rows.length,
          failed: stats.failed,
          avg: stats.avgLatency ?? 0,
        })}
      </p>
      <LatencyBars rows={rows} />
      <ul
        aria-label={t('history.list')}
        className="divide-y divide-border rounded-lg border border-border"
      >
        {rows.map((r, i) => (
          <li
            key={`${String(r.at)}-${String(i)}`}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-1.5 text-xs"
          >
            <StatusShape state={r.ok ? 'healthy' : 'failed'} />
            <span className="text-muted-foreground">
              {formatAbsoluteTime(new Date(r.at * 1000).toISOString())}
            </span>
            <span>{t(r.ok ? 'history.ok' : 'history.failed')}</span>
            <span className="ml-auto tabular-nums">{r.latency_ms} ms</span>
            {r.code || r.reason ? (
              <span className="basis-full break-words text-destructive">
                {[r.code ? t('cause.code', { code: r.code }) : '', r.reason]
                  .filter(Boolean)
                  .join(', ')}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function MonitorHistoryModal({
  monitor,
  onClose,
}: {
  monitor: Monitor | null
  onClose: () => void
}) {
  const { t } = useTranslation('monitors')
  return (
    <ModalShell
      open={monitor !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('history.title', { name: monitor?.name ?? '' })}
      subtitle={t('history.description')}
    >
      {monitor ? <HistoryBody monitor={monitor} /> : null}
    </ModalShell>
  )
}

// ref: f9ae0661c3f7
