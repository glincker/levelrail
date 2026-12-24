import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { formatDateTime } from '@/lib/formatDate'
import { formatSpan, measuredRuns } from '@/lib/rehearsal'
import type { RecoveryRehearsal } from '../../queries/controlPlaneDr'

const BAR_WIDTH = 10
const BAR_GAP = 4
const CHART_HEIGHT = 48
const MIN_BAR = 2

function RehearsalChart({ runs }: { runs: RecoveryRehearsal[] }) {
  const { t } = useTranslation('recoveryRehearsal')
  const target = runs.at(-1)?.target_rto_seconds ?? 0
  const top = Math.max(target, ...runs.map((r) => r.measured_rto_seconds), 1)
  const scale = (seconds: number) => (seconds / top) * CHART_HEIGHT
  const width = runs.length * (BAR_WIDTH + BAR_GAP) - BAR_GAP
  return (
    <figure className="space-y-1">
      <svg
        role="img"
        aria-label={t('history.chart')}
        viewBox={`0 0 ${width} ${CHART_HEIGHT}`}
        className="h-16 max-w-full"
      >
        {runs.map((r, i) => {
          const height = Math.max(MIN_BAR, scale(r.measured_rto_seconds))
          const over = r.state === 'failed' || r.rto_met === false
          return (
            <rect
              key={r.id}
              x={i * (BAR_WIDTH + BAR_GAP)}
              y={CHART_HEIGHT - height}
              width={BAR_WIDTH}
              height={height}
              rx={2}
              className={over ? 'fill-destructive' : 'fill-success'}
            >
              <title>
                {t('history.bar', {
                  when: formatDateTime(new Date(r.started_at)),
                  time: formatSpan(r.measured_rto_seconds),
                  state: t(`state.${r.state}`),
                })}
              </title>
            </rect>
          )
        })}
        {target > 0 ? (
          <line
            x1={0}
            x2={width}
            y1={CHART_HEIGHT - scale(target)}
            y2={CHART_HEIGHT - scale(target)}
            strokeDasharray="3 2"
            className="stroke-muted-foreground"
          />
        ) : null}
      </svg>
      {target > 0 ? (
        <figcaption className="text-xs text-muted-foreground">
          {t('history.target', { target: formatSpan(target) })}
        </figcaption>
      ) : null}
    </figure>
  )
}

const STATE_VARIANT = {
  passed: 'success',
  failed: 'destructive',
  running: 'info',
  interrupted: 'warning',
} as const

/** Past runs, newest first, with a chart once two of them measured a time. */
export function RehearsalHistory({ runs }: { runs: RecoveryRehearsal[] }) {
  const { t } = useTranslation('recoveryRehearsal')
  if (runs.length === 0) return null
  const measured = measuredRuns(runs)
  return (
    <div className="space-y-2">
      <h4 className="text-xs font-medium text-muted-foreground">
        {t('history.title')}
      </h4>
      {measured.length > 1 ? <RehearsalChart runs={measured} /> : null}
      <ul className="divide-y divide-border text-sm">
        {runs.map((r) => (
          <li
            key={r.id}
            className="flex flex-wrap items-center justify-between gap-2 py-1.5"
          >
            <span>{formatDateTime(new Date(r.started_at))}</span>
            <span className="flex items-center gap-2 tabular-nums">
              {r.state === 'interrupted'
                ? null
                : formatSpan(r.measured_rto_seconds)}
              <Badge variant={STATE_VARIANT[r.state]}>
                {t(`state.${r.state}`)}
              </Badge>
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 424253b27892
