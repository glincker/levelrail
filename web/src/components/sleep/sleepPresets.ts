import { sleepingHours, weekGrid } from '../schedule/scheduleGrid'

export interface SleepPreset {
  id: 'nights' | 'weekends' | 'business' | 'lunch' | 'custom'
  sleep: string
  wake: string
}

// Starting points only; every cron stays editable under Advanced.
export const SLEEP_PRESETS: readonly SleepPreset[] = [
  { id: 'nights', sleep: '0 20 * * *', wake: '0 7 * * *' },
  { id: 'weekends', sleep: '0 20 * * 5', wake: '0 7 * * 1' },
  { id: 'business', sleep: '0 18 * * *', wake: '0 9 * * 1-5' },
  { id: 'lunch', sleep: '0 12 * * 1-5', wake: '0 13 * * 1-5' },
  { id: 'custom', sleep: '0 22 * * *', wake: '0 6 * * *' },
]

export function presetFor(sleep: string, wake: string): SleepPreset['id'] {
  const hit = SLEEP_PRESETS.find(
    (p) =>
      p.id !== 'custom' && p.sleep === sleep.trim() && p.wake === wake.trim(),
  )
  return hit?.id ?? 'custom'
}

export function savedHours(sleep: string, wake: string): number {
  return sleepingHours(weekGrid(sleep, wake))
}

// Idle minutes used when one click turns sleep on; env seeds it.
const rawIdle = Number(import.meta.env.VITE_SLEEP_SCHEDULE_ENABLE_IDLE_MINUTES)
export const ENABLE_IDLE_MINUTES =
  Number.isInteger(rawIdle) && rawIdle > 0 ? rawIdle : 30

// ref: 7883c9670efb
