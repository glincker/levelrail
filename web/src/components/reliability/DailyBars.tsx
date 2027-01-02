import { formatCalendarDate } from '@/lib/formatDate'

// Server days are UTC: read as local midnight so no zone shifts them.
const axisDay = (day: string | undefined) =>
  day
    ? formatCalendarDate(`${day.slice(0, 10)}T00:00:00`, {
        month: 'short',
        day: 'numeric',
      })
    : ''

export interface DailySeries {
  label: string
  className: string
  values: number[]
}

/** Stacked bars, one per day. Plain SVG so it prints as drawn. */
export function DailyBars({
  title,
  days,
  series,
}: {
  title: string
  days: string[]
  series: DailySeries[]
}) {
  const totals = days.map((_, i) =>
    series.reduce((sum, s) => sum + (s.values[i] ?? 0), 0),
  )
  const max = Math.max(1, ...totals)
  return (
    <figure className="break-inside-avoid rounded-xl border border-border bg-card p-4">
      <figcaption className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-medium">{title}</span>
        <ul className="flex gap-3 text-xs text-muted-foreground">
          {series.map((s) => (
            <li key={s.label} className="flex items-center gap-1">
              <svg viewBox="0 0 8 8" className="size-2" aria-hidden="true">
                <rect width="8" height="8" rx="2" className={s.className} />
              </svg>
              {s.label} {s.values.reduce((a, b) => a + b, 0)}
            </li>
          ))}
        </ul>
      </figcaption>
      <svg
        role="img"
        aria-label={title}
        viewBox={`0 0 ${days.length * 10} 100`}
        preserveAspectRatio="none"
        className="mt-3 h-32 w-full border-b border-border"
      >
        {days.map((day, i) => {
          let top = 100
          return series.map((s) => {
            const value = s.values[i] ?? 0
            const height = (value / max) * 100
            top -= height
            return value ? (
              <rect
                key={`${day}-${s.label}`}
                x={i * 10 + 1}
                y={top}
                width="8"
                height={height}
                className={s.className}
              >
                <title>{`${day} ${s.label} ${value}`}</title>
              </rect>
            ) : null
          })
        })}
      </svg>
      <div className="mt-1 flex justify-between text-xs text-muted-foreground tabular-nums">
        <span>{axisDay(days[0])}</span>
        <span>{axisDay(days.at(-1))}</span>
      </div>
    </figure>
  )
}

// ref: ca8f71ce5742
