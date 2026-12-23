import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { formatDate } from '@/lib/formatDate'
import type { ScheduleKind, ScheduleOverview } from '@/queries/schedules'
import { DayStrip } from './DayStrip'
import { findRuns, momentOf, overviewDays, runsOnDay } from './runs'
import { RunList } from './RunList'

// Noon UTC keeps the calendar day stable in every display zone up to 11 hours away.
const dayName = (day: string, options: Intl.DateTimeFormatOptions) =>
  formatDate(`${day}T12:00:00Z`, options)

export function SchedulesTimeline({ data }: { data: ScheduleOverview }) {
  const { t } = useTranslation('schedules')
  const [kind, setKind] = useState<ScheduleKind | null>(null)
  const [picked, setPicked] = useState<string | null>(null)
  const runs = useMemo(() => findRuns(data.items), [data.items])
  const kinds = [...new Set(data.items.map((i) => i.kind))].sort()
  // Clashes are found across all kinds, so filtering never hides a warning.
  const shown = kind ? runs.filter((r) => r.entry.kind === kind) : runs
  const days = overviewDays(data).map((day) => ({
    day,
    runs: runsOnDay(shown, day),
  }))
  const current =
    days.find((d) => d.day === picked) ??
    days.find((d) => d.runs.length > 0) ??
    days[0]
  const today = momentOf(Date.parse(data.from))
  const clashCount = current?.runs.filter((r) => r.run.clashes.length).length

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        {kinds.map((k) => (
          <Button
            key={k}
            size="sm"
            variant={kind === k ? 'default' : 'outline'}
            aria-pressed={kind === k}
            onClick={() => setKind(kind === k ? null : k)}
          >
            {t(`kinds.${k}`)}
          </Button>
        ))}
      </div>
      <div
        role="group"
        aria-label={t('daysLabel')}
        className="flex gap-1.5 overflow-x-auto p-0.5"
      >
        {days.map((d) => {
          const clashes = d.runs.some((r) => r.run.clashes.length > 0)
          return (
            <Button
              key={d.day}
              size="sm"
              variant={d === current ? 'default' : 'outline'}
              aria-pressed={d === current}
              onClick={() => setPicked(d.day)}
              className="shrink-0 gap-1.5"
            >
              {dayName(d.day, { weekday: 'short', day: 'numeric' })}
              <span className="text-xs tabular-nums">{d.runs.length}</span>
              {clashes ? (
                <>
                  <span
                    aria-hidden="true"
                    className="size-2 rounded-full bg-warning"
                  />
                  <span className="sr-only">{t('hasClash')}</span>
                </>
              ) : null}
            </Button>
          )
        })}
      </div>
      {current ? (
        <section className="space-y-2">
          <h2 className="flex flex-wrap items-baseline gap-x-3 text-sm font-medium">
            {dayName(current.day, {
              weekday: 'long',
              month: 'short',
              day: 'numeric',
            })}
            {clashCount ? (
              <span className="text-warning">
                {t('clashTotal', { total: clashCount })}
              </span>
            ) : null}
          </h2>
          {current.runs.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('noRuns')}</p>
          ) : (
            <>
              <DayStrip
                runs={current.runs}
                now={current.day === today.day ? today.minute : null}
                label={t('stripLabel', {
                  total: current.runs.length,
                  clashes: clashCount,
                })}
              />
              <RunList runs={current.runs} />
            </>
          )}
        </section>
      ) : null}
      {data.truncated ? (
        <p className="text-xs text-muted-foreground">{t('truncated')}</p>
      ) : null}
    </div>
  )
}

// ref: 120d039401b1
