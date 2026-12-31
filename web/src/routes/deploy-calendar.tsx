import { TruncatedText } from '../components/ui/TruncatedText'
import { useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import { formatCalendarDate, formatTime } from '@/lib/formatDate'
import {
  addDays,
  calendarDays,
  overlapsDay,
  shiftAnchor,
  startOfDay,
  type CalendarView,
} from '@/lib/calendarGrid'
import { defaultScheduleWhen } from '@/lib/scheduleAt'
import {
  useCreateCalendarFeed,
  useDeployCalendar,
  type CalendarEvent,
} from '@/queries/deployCalendar'
import { usePageTitle } from '../hooks/usePageTitle'
import { PageTemplate } from '../components/shell/PageTemplate'
import { DeploymentsSectionTabs } from '../components/shell/SectionTabGroups'
import { ScheduleFromCalendarDialog } from '../components/deploy/ScheduleFromCalendarDialog'

export const Route = createFileRoute('/deploy-calendar')({
  component: DeployCalendarPage,
})

const DAY_EVENT_LIMIT = 4

function DeployCalendarPage() {
  const t = useUntypedNamespaceT('deployCalendar')
  usePageTitle(t('title'))
  const [view, setView] = useState<CalendarView>('month')
  const [anchor, setAnchor] = useState(() => startOfDay(new Date()))
  const [scheduleAt, setScheduleAt] = useState<string | null>(null)
  const days = calendarDays(anchor, view)
  const first = days[0] ?? anchor
  const calendar = useDeployCalendar(
    first.toISOString(),
    addDays(first, days.length).toISOString(),
  )
  const feed = useCreateCalendarFeed()
  const events = calendar.data?.events ?? []
  const today = startOfDay(new Date())

  const openSchedule = (day: Date) => {
    const fallback = defaultScheduleWhen(Date.now())
    if (day <= today) {
      setScheduleAt(fallback)
      return
    }
    const pad = (n: number) => String(n).padStart(2, '0')
    setScheduleAt(
      `${day.getFullYear()}-${pad(day.getMonth() + 1)}-${pad(day.getDate())}T09:00`,
    )
  }

  return (
    <PageTemplate title={t('title')} width="wide">
      <DeploymentsSectionTabs />
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setAnchor(shiftAnchor(anchor, view, -1))
          }}
        >
          {t('previous')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setAnchor(today)
          }}
        >
          {t('today')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setAnchor(shiftAnchor(anchor, view, 1))
          }}
        >
          {t('next')}
        </Button>
        <h2 className="text-sm font-medium">
          {formatCalendarDate(anchor, {
            month: 'long',
            year: 'numeric',
          })}
        </h2>
        <div className="ml-auto flex gap-1">
          {(['month', 'week'] as const).map((v) => (
            <Button
              key={v}
              size="sm"
              variant={view === v ? 'default' : 'outline'}
              aria-pressed={view === v}
              onClick={() => {
                setView(v)
              }}
            >
              {t(v)}
            </Button>
          ))}
          <Button
            size="sm"
            variant="outline"
            disabled={feed.isPending}
            onClick={() => {
              feed.mutate()
            }}
          >
            {t('subscribe')}
          </Button>
        </div>
      </div>
      {feed.data ? (
        <p className="text-sm break-all">
          {t('feedOnce')}{' '}
          <code className="select-all font-mono text-xs">{feed.data.url}</code>
        </p>
      ) : null}
      {feed.isError || calendar.isError ? (
        <LoadError
          error={feed.error ?? calendar.error}
          onRetry={() => {
            if (feed.isError) feed.mutate()
            void calendar.refetch()
          }}
        />
      ) : null}
      {calendar.data?.truncated ? (
        <p className="text-sm text-muted-foreground">{t('truncated')}</p>
      ) : null}
      <ul className="grid grid-cols-1 gap-px overflow-hidden rounded-lg border bg-border sm:grid-cols-7">
        {days.map((day) => (
          <DayCell
            key={day.toISOString()}
            day={day}
            muted={view === 'month' && day.getMonth() !== anchor.getMonth()}
            isToday={day.getTime() === today.getTime()}
            events={events.filter((e) => overlapsDay(e.start, e.end, day))}
            limit={view === 'week' ? Infinity : DAY_EVENT_LIMIT}
            onSchedule={day >= today ? openSchedule : undefined}
          />
        ))}
      </ul>
      {scheduleAt !== null ? (
        <ScheduleFromCalendarDialog
          initialWhen={scheduleAt}
          onClose={() => {
            setScheduleAt(null)
          }}
        />
      ) : null}
    </PageTemplate>
  )
}

function DayCell({
  day,
  muted,
  isToday,
  events,
  limit,
  onSchedule,
}: {
  day: Date
  muted: boolean
  isToday: boolean
  events: CalendarEvent[]
  limit: number
  onSchedule?: (day: Date) => void
}) {
  const t = useUntypedNamespaceT('deployCalendar')
  const freezes = events.filter((e) => e.kind === 'freeze')
  const rest = events.filter((e) => e.kind !== 'freeze')
  const date = formatCalendarDate(day, {
    weekday: 'short',
    day: 'numeric',
  })
  return (
    <li
      className={cn(
        'min-h-24 space-y-1 p-2 text-xs',
        freezes.length > 0 ? 'bg-amber-500/15' : 'bg-background',
        muted && 'text-muted-foreground',
      )}
    >
      <div className="flex items-center justify-between">
        <span className={cn(isToday && 'font-semibold text-foreground')}>
          {date}
        </span>
        {onSchedule ? (
          <button
            type="button"
            className="rounded px-1 outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring/60"
            aria-label={t('scheduleOn', { date })}
            onClick={() => {
              onSchedule(day)
            }}
          >
            +
          </button>
        ) : null}
      </div>
      {freezes.map((f) => (
        <TruncatedText
          key={f.id}
          as="p"
          className="font-medium"
          text={t('freeze', { name: f.app || f.title })}
        />
      ))}
      {rest.slice(0, limit).map((e) => (
        <p key={e.id} className="flex items-center gap-1">
          <TruncatedText
            as={Link}
            className="underline-offset-4 hover:underline"
            tagProps={{ to: '/apps/$name', params: { name: e.app } }}
            text={`${t(`kind.${e.kind}`)} ${e.app}`}
          />
          <span className="shrink-0 text-muted-foreground">
            {formatTime(e.start, {
              hour: '2-digit',
              minute: '2-digit',
            })}
          </span>
        </p>
      ))}
      {rest.length > limit ? (
        <p className="text-muted-foreground">
          {t('more', { count: rest.length - limit })}
        </p>
      ) : null}
    </li>
  )
}

// ref: a653921b3f69
