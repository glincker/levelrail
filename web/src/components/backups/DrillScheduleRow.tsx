import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  useDatabaseDrillSchedule,
  useDatabaseDrillTrend,
  useSetDatabaseDrillSchedule,
  type DatabaseDrillEntry,
} from '../../queries/databaseDrillSchedule'
import { DrillAssertionForm } from './DrillAssertionForm'

const CHOICES = ['default', 'off', '1d', '7d', '30d'] as const

function stripClass(status: string): string {
  if (status === 'passed') return 'bg-success'
  if (status === 'failed') return 'bg-destructive'
  return 'bg-muted-foreground'
}

// Labels are passed in so no translate function crosses a typed boundary.
function lastBadge(
  labels: Record<'none' | 'passed' | 'failed' | 'running' | 'canceled', string>,
  latest: DatabaseDrillEntry | undefined,
) {
  if (!latest) return <Badge variant="muted">{labels.none}</Badge>
  if (latest.status === 'passed')
    return <Badge variant="success">{labels.passed}</Badge>
  if (latest.status === 'failed')
    return <Badge variant="destructive">{labels.failed}</Badge>
  if (latest.status === 'canceled')
    return <Badge variant="muted">{labels.canceled}</Badge>
  return <Badge variant="info">{labels.running}</Badge>
}

// Compact cadence select, last result badge and a pass or fail strip, oldest first.
export function DrillScheduleRow({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('backups')
  const schedule = useDatabaseDrillSchedule(databaseName)
  const trend = useDatabaseDrillTrend(databaseName)
  const save = useSetDatabaseDrillSchedule(databaseName)

  if (schedule.isLoading || trend.isLoading)
    return <Skeleton className="h-9 w-full" />
  if (!schedule.data) return null

  const drills = trend.data?.drills ?? []
  const current = schedule.data.inherited ? 'default' : schedule.data.every
  const options = CHOICES.includes(current as (typeof CHOICES)[number])
    ? CHOICES
    : [...CHOICES, current]

  function handleChange(every: string) {
    save.mutate(every, {
      onError: (error) =>
        toast.add({
          title: t('drillSchedule.saveFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex items-center gap-2">
        <span className="text-sm text-muted-foreground">
          {t('drillSchedule.label')}
        </span>
        <NativeSelect
          aria-label={t('drillSchedule.label')}
          value={current}
          disabled={save.isPending}
          onChange={(e) => handleChange(e.target.value)}
        >
          {options.map((o) => (
            <option key={o} value={o}>
              {o === 'default'
                ? t('drillSchedule.choice.default')
                : o === 'off'
                  ? t('drillSchedule.choice.off')
                  : t('drillSchedule.choice.every', { every: o })}
            </option>
          ))}
        </NativeSelect>
      </div>
      <div className="flex items-center gap-2">
        {lastBadge(
          {
            none: t('drillSchedule.none'),
            passed: t('drillSchedule.passed'),
            failed: t('drillSchedule.failed'),
            running: t('drillSchedule.running'),
            canceled: t('drillSchedule.canceled'),
          },
          drills[0],
        )}
        <ol
          className="flex items-center gap-0.5"
          aria-label={t('drillSchedule.trend')}
        >
          {[...drills].reverse().map((d) => (
            <li
              key={d.id}
              title={`${d.status} ${formatDateTime(d.started_at)}`}
              className={`h-4 w-1.5 rounded-sm ${stripClass(d.status)}`}
            />
          ))}
        </ol>
      </div>
      <DrillAssertionForm database={databaseName} />
    </div>
  )
}

// ref: a545374bcc3a
