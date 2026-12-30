import { formatWait } from '../../../lib/formatWait'
import type { Drill } from '../../../types/projectDrill'

export type DrillT = (key: string, options?: Record<string, unknown>) => string

const REASONS = [
  'no_backup',
  'backup_target_not_drillable',
  'no_health_check',
  'external_database',
  'other_server',
  'no_access',
  'engine_unsupported',
  'nothing_to_restore',
  'rehearsal_unavailable',
  'low_disk',
  'busy',
  'restore_failed',
  'unhealthy',
  'run_error',
  'timed_out',
  'cancelled',
  'interrupted',
]

/** A code this build does not know is shown as it is, never dropped. */
export function reasonText(t: DrillT, code: string | undefined): string {
  if (!code) return t('reason.unknown')
  return REASONS.includes(code) ? t(`reason.${code}`) : code
}

export const duration = (t: DrillT, seconds: number | null | undefined) =>
  seconds === null || seconds === undefined
    ? t('unknown')
    : formatWait(Math.round(seconds))

export function age(t: DrillT, seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined) return t('unknown')
  if (seconds >= 7200) return t('hours', { count: Math.floor(seconds / 3600) })
  return formatWait(Math.round(seconds))
}

/** The one sentence result. It always says what was not proven. */
export function drillSentence(t: DrillT, drill: Drill): string {
  const total = drill.items.length
  const back = drill.items.filter((i) => i.state === 'proven').length
  if (drill.status === 'running') {
    const done = drill.items.filter(
      (i) => i.state !== 'waiting' && i.state !== 'running',
    ).length
    return t('sentence.running', { done, total })
  }
  const parts: string[] = []
  if (drill.status === 'cancelled' || drill.status === 'interrupted') {
    parts.push(t(`sentence.${drill.status}`, { back, total }))
  } else {
    parts.push(
      drill.measured_seconds === null
        ? t('sentence.backUnknownTime', { back, total })
        : t('sentence.back', {
            back,
            total,
            time: duration(t, drill.measured_seconds),
          }),
    )
    parts.push(
      drill.data_age_seconds === null
        ? t('sentence.ageUnknown')
        : t('sentence.age', { age: age(t, drill.data_age_seconds) }),
    )
  }
  const failed = drill.items.filter((i) => i.state === 'failed')
  if (failed.length > 0)
    parts.push(
      t('sentence.failed', { names: failed.map((i) => i.name).join(', ') }),
    )
  // Anything that did not finish is not proven either.
  const open = drill.items.filter(
    (i) => i.state !== 'proven' && i.state !== 'failed',
  )
  // Items the caller may not see are counted by the server but not listed.
  const hidden = drill.proven + drill.failed + drill.not_proven - total
  if (hidden > 0) parts.push(t('sentence.hidden', { count: hidden }))
  if (open.length === 0) {
    if (hidden <= 0) parts.push(t('sentence.allProven'))
  } else
    parts.push(
      t('sentence.notProven', {
        names: open
          .map((i) =>
            i.reason_code
              ? `${i.name} (${reasonText(t, i.reason_code)})`
              : i.name,
          )
          .join(', '),
      }),
    )
  return parts.join(' ')
}

export function drillReport(t: DrillT, project: string, drill: Drill): string {
  const lines = drill.items.map((i) => {
    const bits = [t(`itemState.${i.state}`)]
    if (i.reason_code) bits.push(reasonText(t, i.reason_code))
    bits.push(
      t('report.restore', { time: duration(t, i.restore_seconds) }),
      t('report.start', { time: duration(t, i.start_seconds) }),
      t('report.backup', { at: i.backup_at ?? t('unknown') }),
    )
    return `- ${i.name} (${t(`kind.${i.kind}`)}): ${bits.join(', ')}`
  })
  return [
    `# ${t('report.title', { project })}`,
    '',
    drill.started_at,
    '',
    drillSentence(t, drill),
    '',
    ...lines,
    '',
    t('limits'),
    '',
  ].join('\n')
}

// ref: 332b94e7cbd4
