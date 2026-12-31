import i18n from 'i18next'
import { z } from 'zod'
import { CRON_MACROS, parseCron } from './cronNext'

function formCheck(key: string, fallback: string): string {
  if (!i18n.isInitialized) return fallback
  return i18n.t(`formChecks:${key}`, { defaultValue: fallback })
}

// Shared cron-schedule form logic between BackupScheduleForm (a
// database's backup schedule) and VolumeBackupScheduleForm (an app
// service volume's), extracted so both forms present the exact same
// daily/weekly/custom-cron UI over the exact same internal/cronexpr
// 5-field grammar instead of drifting apart independently. Only exposes
// daily/weekly at a fixed time plus a raw cron escape hatch, not the
// full grammar internal/cronexpr actually parses.

// Weekday name for a cron day-of-week (0 = Sunday); 2023-01-01 was a Sunday.
export function weekdayLabel(day: number, locale: string): string {
  return new Intl.DateTimeFormat(locale, {
    weekday: 'long',
    timeZone: 'UTC',
  }).format(Date.UTC(2023, 0, 1 + day))
}

export interface CronFieldsValues {
  frequency: 'daily' | 'weekly' | 'custom'
  time: string
  weekday: string
  customCron: string
}

// Validates the daily/weekly/custom shape shared by every cron builder
// (BackupScheduleFormView, ScheduledTaskDialog): a real time for
// daily/weekly, a 5-field cron for custom. Exported so a caller with its
// own schema (fields beyond backup targeting/retention) can compose this
// via superRefine instead of re-implementing the same rule.
export function refineCronFields(
  data: Pick<CronFieldsValues, 'frequency' | 'time' | 'customCron'>,
  ctx: z.RefinementCtx,
): void {
  // Warm the lazy namespace so messages are translated by the next check.
  if (i18n.isInitialized) void i18n.loadNamespaces('formChecks')
  if (data.frequency === 'custom') {
    const fields = data.customCron.split(/\s+/).filter(Boolean)
    const isMacro =
      fields.length === 1 &&
      CRON_MACROS.includes((fields[0] ?? '').toLowerCase())
    if (!isMacro && fields.length !== 5) {
      ctx.addIssue({
        code: 'custom',
        message: formCheck(
          'cronFields',
          'Cron expression needs 5 fields: minute hour day-of-month month day-of-week',
        ),
        path: ['customCron'],
      })
    } else if (!parseCron(data.customCron)) {
      ctx.addIssue({
        code: 'custom',
        message: formCheck(
          'cronValues',
          'Cron expression has a value out of range or a bad step',
        ),
        path: ['customCron'],
      })
    }
  } else if (!/^([01]\d|2[0-3]):([0-5]\d)$/.test(data.time)) {
    ctx.addIssue({
      code: 'custom',
      message: formCheck('time', 'Enter a valid time'),
      path: ['time'],
    })
  }
}

export const scheduleSchema = z
  .object({
    targetId: z
      .string()
      .trim()
      .min(1, {
        error: () => formCheck('backupTarget', 'Choose a backup target'),
      }),
    frequency: z.enum(['daily', 'weekly', 'custom']),
    time: z.string().trim(),
    weekday: z.string().trim(),
    customCron: z.string().trim(),
    retain: z.string().trim(),
    retainDays: z.string().trim(),
  })
  .superRefine((data, ctx) => {
    refineCronFields(data, ctx)
    const retain = Number(data.retain)
    if (!Number.isInteger(retain) || retain < 0) {
      ctx.addIssue({
        code: 'custom',
        message: formCheck(
          'retention',
          'Retention must be a whole number, 0 or more',
        ),
        path: ['retain'],
      })
    }
    const retainDays = Number(data.retainDays)
    if (!Number.isInteger(retainDays) || retainDays < 0) {
      ctx.addIssue({
        code: 'custom',
        message: formCheck(
          'retention',
          'Retention must be a whole number, 0 or more',
        ),
        path: ['retainDays'],
      })
    }
  })

export type ScheduleFormValues = z.infer<typeof scheduleSchema>

export function toCron(
  values: Pick<
    CronFieldsValues,
    'frequency' | 'time' | 'weekday' | 'customCron'
  >,
): string {
  if (values.frequency === 'custom') {
    return values.customCron.trim()
  }
  const timeParts = values.time.split(':')
  const hour = String(Number(timeParts[0] ?? '0'))
  const minute = String(Number(timeParts[1] ?? '0'))
  if (values.frequency === 'daily') {
    return `${minute} ${hour} * * *`
  }
  return `${minute} ${hour} * * ${values.weekday}`
}

// Inverse of toCron; anything not matching its daily/weekly shapes falls
// back to the custom cron field with the raw string intact.
export function fromCron(cron: string | undefined): CronFieldsValues {
  const raw = cron ?? ''
  const parts = raw.trim().split(/\s+/)
  const isNum = (s: string) => /^\d{1,2}$/.test(s)
  if (parts.length === 5) {
    const minute = parts[0] ?? ''
    const hour = parts[1] ?? ''
    const dom = parts[2] ?? ''
    const month = parts[3] ?? ''
    const dow = parts[4] ?? ''
    if (dom === '*' && month === '*' && isNum(minute) && isNum(hour)) {
      const time = `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`
      if (dow === '*') {
        return { frequency: 'daily', time, weekday: '0', customCron: raw }
      }
      if (isNum(dow)) {
        return { frequency: 'weekly', time, weekday: dow, customCron: raw }
      }
    }
  }
  return { frequency: 'custom', time: '03:00', weekday: '0', customCron: raw }
}

function retentionText(key: string, fallback: string, count?: number): string {
  if (!i18n.isInitialized) return fallback
  return i18n.t(`common:scheduleRetention.${key}`, {
    count,
    defaultValue: fallback,
  })
}

// scheduleRetentionSummary describes the retain/retainDays pair in the
// same "keeping the last N backups" / "deleting backups older than N
// days" / "keeping every backup" language both forms' summary line uses.
export function scheduleRetentionSummary(
  retain: number | undefined,
  retainDays: number | undefined,
): string {
  const parts: string[] = []
  const r = retain ?? 0
  const rd = retainDays ?? 0
  if (r > 0) {
    parts.push(retentionText('last', `keeping the last ${r} backups`, r))
  }
  if (rd > 0) {
    parts.push(
      retentionText('older', `deleting backups older than ${rd} days`, rd),
    )
  }
  if (r <= 0 && rd <= 0) {
    parts.push(retentionText('all', 'keeping every backup'))
  }
  return parts.join(', ')
}
