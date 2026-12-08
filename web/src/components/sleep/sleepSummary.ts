import type { TFunction } from 'i18next'
import { formatBytes } from '../../lib/format'
import type { AppSleep, SleepSuggestion } from '../../queries/appSleep'
import type { Tone } from '../kit/tone'

/** The largest whole unit of a quiet window, never rounded up. */
export function quietPeriod(seconds: number): {
  unit: 'day' | 'hour' | 'minute'
  count: number
} {
  if (seconds >= 86400)
    return { unit: 'day', count: Math.floor(seconds / 86400) }
  if (seconds >= 3600)
    return { unit: 'hour', count: Math.floor(seconds / 3600) }
  return { unit: 'minute', count: Math.max(1, Math.floor(seconds / 60)) }
}

export type SleepPageState = 'asleep' | 'awake' | 'off' | 'blocked'

export const SLEEP_STATE_TONE: Record<SleepPageState, Tone> = {
  asleep: 'info',
  awake: 'success',
  off: 'neutral',
  blocked: 'warning',
}

export function sleepPageState(sleep: AppSleep): SleepPageState {
  if (sleep.sleeping) return 'asleep'
  if (sleep.enabled) return 'awake'
  return sleep.eligible ? 'off' : 'blocked'
}

/** sleepSentence says what is true now, preferring measured idle time when off. */
export function sleepSentence(
  t: TFunction<'sleepHistory'>,
  sleep: AppSleep,
  suggestion: SleepSuggestion | null,
): string {
  const state = sleepPageState(sleep)
  if (state === 'asleep') return t('page.asleepBody')
  if (state === 'awake')
    return t('page.awakeBody', { minutes: sleep.settings.idle_minutes })
  if (state === 'blocked')
    return t('page.blockedBody', {
      titles: sleep.blockers.map((b) => b.title).join(', '),
    })
  if (!suggestion) return t('page.offBody')
  const quiet = quietPeriod(suggestion.window_seconds)
  return t('suggestion.detail', {
    period: t(`suggestion.period.${quiet.unit}`, { count: quiet.count }),
    size: formatBytes(suggestion.memory_bytes),
    minutes: suggestion.idle_minutes,
  })
}

// ref: 64c686fb161d
