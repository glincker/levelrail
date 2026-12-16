import type { OnCallHandoff } from '../queries/oncall'

export type OnCallPresetId = 'weeklyMon' | 'daily' | 'weeklyFri'

export interface OnCallPreset {
  id: OnCallPresetId
  handoff: OnCallHandoff
  weekday: number
  time: string
}

// The first entry is the recommended one and matches the dialog's old defaults.
export const ONCALL_PRESETS: readonly OnCallPreset[] = [
  { id: 'weeklyMon', handoff: 'weekly', weekday: 1, time: '09:00' },
  { id: 'daily', handoff: 'daily', weekday: 1, time: '09:00' },
  { id: 'weeklyFri', handoff: 'weekly', weekday: 5, time: '17:00' },
]

export function matchOnCallPreset(
  handoff: OnCallHandoff,
  weekday: number,
  time: string,
): OnCallPresetId | null {
  const hit = ONCALL_PRESETS.find(
    (p) =>
      p.handoff === handoff &&
      p.time === time &&
      (handoff === 'daily' || p.weekday === weekday),
  )
  return hit?.id ?? null
}

// ref: bb14801d4736
