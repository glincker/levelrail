import { useTranslation } from 'react-i18next'
import type { BackupDay } from '../../../queries/databaseInsights'

// Height differs as well as color, so a failed day is visible without color.
function cellLook(day: BackupDay): string {
  if (day.failed > 0 && day.succeeded > 0) return 'h-3 bg-tone-warning'
  if (day.failed > 0) return 'h-1.5 bg-tone-danger'
  if (day.succeeded > 0) return 'h-4 bg-tone-success'
  if (day.running > 0) return 'h-4 bg-tone-info motion-safe:animate-pulse'
  return 'h-4 border border-dashed border-border'
}

/** DayStrip is the recent backup history of one resource, one mark per day. */
export function DayStrip({ days }: { days: BackupDay[] }) {
  const { t } = useTranslation('backupsToday')
  const good = days.filter((d) => d.succeeded > 0).length
  const failed = days.filter((d) => d.failed > 0).length
  return (
    <span
      role="img"
      aria-label={t('strip', { days: days.length, good, failed })}
      className="flex h-4 items-end gap-0.5"
    >
      {days.map((day) => (
        <span
          key={day.date}
          title={`${day.date}: ${t('stripDay', { good: day.succeeded, failed: day.failed })}`}
          className={`w-1.5 rounded-[2px] ${cellLook(day)}`}
        />
      ))}
    </span>
  )
}

// ref: a48b2a41da51
