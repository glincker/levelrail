import type { TFunction } from 'i18next'
import type { SleepSavings } from '../queries/appSleep'
import { formatSleepDuration } from './sleepTimeline'

/** savingsText states measured savings, or says they are unknown; same figures as the CLI. */
export function savingsText(
  t: TFunction<'sleepHistory'>,
  s: SleepSavings | undefined,
): string {
  if (!s || s.asleep_seconds === 0) return t('stats.none')
  const asleep = formatSleepDuration(s.asleep_seconds)
  if (s.memory_gib_hours === null) return t('savings.unknown', { asleep })
  const parts = [
    t('savings.memory', { value: s.memory_gib_hours.toFixed(2) }),
    ...(s.cpu_core_hours === null
      ? []
      : [t('savings.cpu', { value: s.cpu_core_hours.toFixed(2) })]),
  ]
  const text = t('savings.line', { saved: parts.join(', '), asleep })
  return s.measured_seconds < s.asleep_seconds
    ? `${text} ${t('savings.partial', { measured: formatSleepDuration(s.measured_seconds) })}`
    : text
}

// ref: b4fb365886b4
