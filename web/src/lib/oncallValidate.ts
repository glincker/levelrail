export type ScheduleErrorKey = 'name' | 'timezone' | 'time' | 'date'

// Mirrors Schedule.Validate in internal/oncall/rotation.go.
export function validateSchedule(f: {
  name: string
  timezone: string
  handoff_time: string
  start_date: string
}): ScheduleErrorKey | null {
  if (!f.name.trim()) return 'name'
  try {
    new Intl.DateTimeFormat('en', { timeZone: f.timezone })
  } catch {
    return 'timezone'
  }
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(f.handoff_time)) return 'time'
  if (!/^\d{4}-\d{2}-\d{2}$/.test(f.start_date)) return 'date'
  return null
}

// Matches the server rule: user_id required, ends_at after starts_at.
export function overrideError(
  userId: string,
  starts: string,
  ends: string,
): 'person' | 'range' | null {
  if (!userId) return 'person'
  const a = Date.parse(starts)
  const b = Date.parse(ends)
  if (Number.isNaN(a) || Number.isNaN(b) || b <= a) return 'range'
  return null
}

// ref: 651858c2b89f
