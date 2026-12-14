import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { hourlyCoverage } from '@/lib/oncallTimeline'
import { formatDateTime } from '@/lib/formatDate'
import type { OnCallSchedule } from '../../queries/oncall'
import { PERSON_COLORS } from './oncallUsers'

const DAYS = 7

// Seven days of hourly cells coloured by who covers them; an override gets a ring.
export function WeekStrip({
  schedule,
  nameOf,
  from,
}: Readonly<{
  schedule: OnCallSchedule
  nameOf: (id: string) => string
  from: number
}>) {
  const { t } = useTranslation('oncall')
  const cells = useMemo(
    () => hourlyCoverage(schedule, from, DAYS * 24),
    [schedule, from],
  )
  const order = useMemo(
    () => schedule.members.map((m) => m.user_id),
    [schedule.members],
  )
  const colorOf = (id: string) =>
    PERSON_COLORS[Math.max(order.indexOf(id), 0) % PERSON_COLORS.length]
  const people = [...new Set(cells.flatMap((c) => (c ? [c.userId] : [])))]

  if (cells.every((c) => c === null)) {
    return <p className="text-xs text-muted-foreground">{t('noMembers')}</p>
  }
  return (
    <div className="space-y-1.5">
      <div
        role="img"
        aria-label={t('stripLabel', { name: schedule.name })}
        className="grid grid-cols-7 gap-px text-xs text-muted-foreground"
      >
        {Array.from({ length: DAYS }, (_, d) => (
          <span key={d} className="truncate">
            {formatDateTime(from + d * 86_400_000, { weekday: 'short' })}
          </span>
        ))}
      </div>
      <div
        data-testid="week-strip"
        className="grid h-5 grid-cols-[repeat(168,minmax(0,1fr))] overflow-hidden rounded-md"
      >
        {cells.map((c, i) => (
          <span
            key={i}
            title={
              c
                ? `${nameOf(c.userId)}${c.override ? ` (${t('override')})` : ''}`
                : ''
            }
            className={`${c ? colorOf(c.userId) : 'bg-muted'} ${c?.override ? 'opacity-60' : ''}`}
          />
        ))}
      </div>
      <ul className="flex flex-wrap gap-x-3 gap-y-1 text-xs">
        {people.map((id) => (
          <li key={id} className="flex items-center gap-1.5">
            <span
              aria-hidden="true"
              className={`size-2.5 rounded-sm ${colorOf(id)}`}
            />
            {nameOf(id)}
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: bf230bc9afd8
