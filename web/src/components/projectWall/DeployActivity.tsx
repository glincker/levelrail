import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { formatDate } from '../../lib/formatDate'
import { ACTIVITY_DAYS, type DayBucket } from './boardData'

const BAR = 10
const HEIGHT = 28

export function DeployActivity({ days }: { days: DayBucket[] }) {
  const t = useUntypedNamespaceT('canvas')
  const total = days.reduce((sum, d) => sum + d.total, 0)
  const failed = days.reduce((sum, d) => sum + d.failed, 0)
  const max = Math.max(1, ...days.map((d) => d.total))
  return (
    <div className="space-y-1">
      <svg
        role="img"
        aria-label={t('board.chart', {
          count: total,
          failed,
          days: ACTIVITY_DAYS,
        })}
        viewBox={`0 0 ${Math.max(days.length, 1) * BAR} ${HEIGHT}`}
        preserveAspectRatio="none"
        className="relative z-10 h-7 w-full"
      >
        {days.map((d, i) => {
          const h = d.total === 0 ? 2 : Math.max(5, (d.total / max) * HEIGHT)
          const bad = d.total === 0 ? 0 : (d.failed / d.total) * h
          return (
            <g key={d.day}>
              <title>
                {t('board.chartDay', {
                  date: formatDate(new Date(d.day).toISOString()),
                  count: d.total,
                  failed: d.failed,
                })}
              </title>
              <rect
                x={i * BAR}
                y={0}
                width={BAR}
                height={HEIGHT}
                className="fill-transparent"
              />
              <rect
                x={i * BAR + 1}
                y={HEIGHT - h}
                width={BAR - 2}
                height={h - bad}
                className={
                  d.total === 0
                    ? 'fill-tone-neutral-border'
                    : 'fill-tone-accent-solid'
                }
              />
              <rect
                x={i * BAR + 1}
                y={HEIGHT - bad}
                width={BAR - 2}
                height={bad}
                className="fill-tone-danger-solid"
              />
            </g>
          )
        })}
      </svg>
      <p className="text-xs text-muted-foreground">
        {t('board.chartSummary', { count: total, days: ACTIVITY_DAYS })}
      </p>
    </div>
  )
}

// ref: f8c86793d5e6
