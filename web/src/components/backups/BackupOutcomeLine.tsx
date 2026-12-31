import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isValidTimeZone, nextRuns, parseCron } from '../../lib/cronNext'

// BackupOutcomeLine says what saving the form will do, from the form state alone.
export function BackupOutcomeLine({
  name,
  target,
  cron,
  timezone,
  retain,
  retainDays,
  now,
}: Readonly<{
  name: string
  target?: string
  cron: string
  timezone: string
  retain: string
  retainDays: string
  now?: number
}>) {
  const { t, i18n } = useTranslation('backups')
  const [mountedAt] = useState(() => Date.now())
  const zone = timezone.trim() || 'UTC'
  const spec = parseCron(cron)
  if (!target || !spec || !isValidTimeZone(zone)) return null
  const next = nextRuns(spec, zone, now ?? mountedAt, 1)[0]
  if (next === undefined) return null
  const when = new Intl.DateTimeFormat(i18n.language, {
    timeZone: zone,
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(new Date(next))
  const count = Number(retain)
  const days = Number(retainDays)
  return (
    <p className="text-sm text-foreground">
      {t('outcome.base', { name, target, when, zone })}{' '}
      {count > 0 ? `${t('outcome.count', { retain: count })} ` : ''}
      {days > 0 ? t('outcome.age', { days }) : ''}
      {count > 0 || days > 0 ? '' : t('outcome.all')}
    </p>
  )
}

// ref: 21986677543e
