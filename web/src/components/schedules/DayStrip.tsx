import { useTranslation } from 'react-i18next'
import type { ScheduleKind } from '@/queries/schedules'
import { cn } from '@/lib/utils'
import { clockLabel, DAY_MINUTES, type DayRun } from './runs'
import { KIND_ICON } from './kinds'

const HOURS = [0, 6, 12, 18, 24]

const pct = (minute: number) => `${String((minute / DAY_MINUTES) * 100)}%`

// Visual summary only: the run list below carries the same facts for keyboard and screen readers.
export function DayStrip({
  runs,
  now,
  label,
}: {
  runs: DayRun[]
  now: number | null
  label: string
}) {
  const { t } = useTranslation('schedules')
  const kinds = [...new Set(runs.map((r) => r.run.entry.kind))].sort()
  const lane = (kind: ScheduleKind) =>
    runs.filter((r) => r.run.entry.kind === kind)

  return (
    <div role="img" aria-label={label} className="rounded-lg border p-2">
      {kinds.map((kind) => {
        const Icon = KIND_ICON[kind]
        return (
          <div key={kind} data-lane={kind} className="flex items-center gap-2">
            <span className="flex w-5 shrink-0 items-center gap-1.5 text-xs sm:w-28">
              <Icon className="size-4 shrink-0" aria-hidden="true" />
              <span className="hidden min-w-0 break-words sm:inline">
                {t(`kinds.${kind}`)}
              </span>
            </span>
            <svg className="h-6 min-w-0 flex-1" aria-hidden="true">
              {HOURS.map((h) => (
                <line
                  key={h}
                  x1={pct(h * 60)}
                  x2={pct(h * 60)}
                  y1="0"
                  y2="100%"
                  className="stroke-border"
                />
              ))}
              {lane(kind).map(({ run, from, to }) => {
                const clash = run.clashes.length > 0
                return (
                  <rect
                    key={run.id}
                    data-clash={clash || undefined}
                    x={pct(Math.min(from, DAY_MINUTES - 8))}
                    y={clash ? 2 : 6}
                    width={to > from ? pct(to - from) : 4}
                    height={clash ? 20 : 12}
                    rx="2"
                    className={cn(clash ? 'fill-warning' : 'fill-primary')}
                  >
                    <title>
                      {`${clockLabel(from)} ${t(`kinds.${kind}`)} ${run.entry.targets.join(', ')}`}
                    </title>
                  </rect>
                )
              })}
              {now === null ? null : (
                <line
                  data-now
                  x1={pct(now)}
                  x2={pct(now)}
                  y1="0"
                  y2="100%"
                  className="stroke-foreground"
                  strokeDasharray="2 2"
                />
              )}
            </svg>
          </div>
        )
      })}
      <div
        aria-hidden="true"
        className="flex justify-between pl-7 text-xs text-muted-foreground tabular-nums sm:pl-30"
      >
        {HOURS.map((h) => (
          <span key={h}>{String(h).padStart(2, '0')}</span>
        ))}
      </div>
    </div>
  )
}

// ref: 0cf4b2ede726
