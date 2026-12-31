import { useTranslation } from 'react-i18next'
import { useBackupDays, type BackupDay } from '../../queries/databaseInsights'

type DayState = 'succeeded' | 'mixed' | 'failed' | 'running' | 'none'

// The mark keeps states apart without relying on color.
const LOOK: Record<DayState, { mark: string; className: string }> = {
  succeeded: { mark: '', className: 'bg-tone-success' },
  mixed: { mark: '!', className: 'bg-tone-warning text-background' },
  failed: { mark: '×', className: 'bg-tone-danger text-background' },
  running: { mark: '…', className: 'bg-tone-info text-background' },
  none: { mark: '', className: 'border border-dashed border-border' },
}

function dayState(day: BackupDay): DayState {
  if (day.succeeded > 0) return day.failed > 0 ? 'mixed' : 'succeeded'
  if (day.failed > 0) return 'failed'
  return day.running > 0 ? 'running' : 'none'
}

export function BackupDayStrip({ databaseName }: { databaseName: string }) {
  const { t, i18n } = useTranslation('databaseInsights')
  const query = useBackupDays(databaseName)
  const days = query.data?.days
  if (!days?.length) return null
  const date = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeZone: 'UTC',
  })
  return (
    <div className="space-y-2">
      <p className="text-sm font-medium">{t('days.title')}</p>
      <ol className="flex flex-wrap gap-1">
        {days.map((day) => {
          const state = dayState(day)
          const label = `${date.format(new Date(`${day.date}T00:00:00Z`))}: ${t(`days.state.${state}`)}`
          return (
            <li
              key={day.date}
              title={label}
              className={`flex size-4 items-center justify-center rounded-sm text-xs leading-none ${LOOK[state].className}`}
            >
              <span aria-hidden="true">{LOOK[state].mark}</span>
              <span className="sr-only">{label}</span>
            </li>
          )
        })}
      </ol>
      <ul className="flex flex-wrap gap-3 text-xs text-muted-foreground">
        {(Object.keys(LOOK) as DayState[]).map((state) => (
          <li key={state} className="flex items-center gap-1">
            <span
              aria-hidden="true"
              className={`flex size-4 items-center justify-center rounded-sm text-xs leading-none ${LOOK[state].className}`}
            >
              {LOOK[state].mark}
            </span>
            {t(`days.state.${state}`)}
          </li>
        ))}
      </ul>
    </div>
  )
}
