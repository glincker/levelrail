import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  AlarmClockGlassIcon,
  ArchiveGlassIcon,
  CalendarClockGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
  TerminalGlassIcon,
  WorkflowGlassIcon,
  WrenchGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { formatDateTime } from '@/lib/formatDate'
import {
  useScheduleOverview,
  type ScheduleEntry,
  type ScheduleKind,
} from '@/queries/schedules'
import { TruncatedText } from '@/components/ui/TruncatedText'

export const Route = createFileRoute('/schedules')({
  component: SchedulesPage,
})

const KIND_ICON: Record<ScheduleKind, UiIcon> = {
  backup: ArchiveGlassIcon,
  task: TerminalGlassIcon,
  restart: RotateCwGlassIcon,
  deploy: RocketGlassIcon,
  sleep: AlarmClockGlassIcon,
  wake: AlarmClockGlassIcon,
  maintenance: WrenchGlassIcon,
  pipeline: WorkflowGlassIcon,
}

function groupByDay(items: ScheduleEntry[]): [string, ScheduleEntry[]][] {
  const days = new Map<string, ScheduleEntry[]>()
  for (const item of items) {
    const day = formatDateTime(item.at, {
      weekday: 'long',
      month: 'short',
      day: 'numeric',
    })
    days.set(day, [...(days.get(day) ?? []), item])
  }
  return [...days.entries()]
}

function SchedulesPage() {
  const { t } = useTranslation('schedules')
  const { data, isPending, isError, refetch } = useScheduleOverview()
  const [kind, setKind] = useState<ScheduleKind | null>(null)
  const items = data?.items ?? []
  const kinds = [...new Set(items.map((i) => i.kind))].sort()
  const shown = kind ? items.filter((i) => i.kind === kind) : items

  return (
    <PageTemplate
      icon={<CalendarClockGlassIcon className="size-6" />}
      title={t('title')}
      description={t('description', { count: data?.days ?? 7 })}
      width="wide"
    >
      {isPending ? (
        <TableSkeleton columnCount={4} />
      ) : isError ? (
        <EmptyState
          kind="error"
          icon={<CalendarClockGlassIcon className="size-6" />}
          title={t('error')}
          action={<Button onClick={() => void refetch()}>{t('retry')}</Button>}
        />
      ) : items.length === 0 ? (
        <EmptyState
          icon={<CalendarClockGlassIcon className="size-6" />}
          title={t('emptyTitle')}
          description={t('emptyDescription')}
        />
      ) : (
        <div className="space-y-4">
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
          {groupByDay(shown).map(([day, entries]) => (
            <section key={day} className="space-y-1">
              <h2 className="text-sm font-medium text-muted-foreground">
                {day}
              </h2>
              <ul className="divide-y rounded-lg border">
                {entries.map((e, i) => {
                  const Icon = KIND_ICON[e.kind]
                  return (
                    <li
                      key={`${e.kind}-${e.at}-${e.targets.join(',')}-${String(i)}`}
                      className="flex items-center gap-3 px-3 py-2 text-sm"
                    >
                      <time className="w-16 shrink-0 tabular-nums">
                        {formatDateTime(e.at, { timeStyle: 'short' })}
                      </time>
                      <Icon className="size-4 shrink-0" aria-hidden="true" />
                      <span className="shrink-0 font-medium">
                        {t(`kinds.${e.kind}`)}
                      </span>
                      <TruncatedText
                        as="span"
                        text={e.targets.join(', ')}
                        className="min-w-0 truncate"
                      />
                      <TruncatedText
                        as="span"
                        text={e.label ?? ''}
                        className="ml-auto truncate text-muted-foreground"
                      />
                    </li>
                  )
                })}
              </ul>
            </section>
          ))}
          {data.truncated ? (
            <p className="text-xs text-muted-foreground">{t('truncated')}</p>
          ) : null}
        </div>
      )}
    </PageTemplate>
  )
}

// ref: 876b5d87fb35
