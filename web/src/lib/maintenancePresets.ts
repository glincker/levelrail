import { wallTimeAt, wallTimeToInstant, type WallTime } from './zonedTime'

export type MaintenancePreset = 'tonight' | 'weekend' | 'custom'

export interface MaintenancePlan {
  startMs: number
  endMs: number
  freeze: boolean
  leadMinutes: number
}

const HOUR_MS = 3_600_000
const START_HOUR = 2

function plusDays(w: WallTime, days: number): WallTime {
  const d = new Date(Date.UTC(w.year, w.month - 1, w.day + days))
  return {
    ...w,
    year: d.getUTCFullYear(),
    month: d.getUTCMonth() + 1,
    day: d.getUTCDate(),
  }
}

// Presets are wall-clock windows in the viewer's zone, always in the future.
export function maintenancePlan(
  preset: Exclude<MaintenancePreset, 'custom'>,
  nowMs: number,
  zone: string,
): MaintenancePlan {
  const today = wallTimeAt(nowMs, zone)
  const at2 = (w: WallTime): WallTime => ({
    ...w,
    hour: START_HOUR,
    minute: 0,
  })
  if (preset === 'tonight') {
    let startMs = wallTimeToInstant(at2(today), zone)
    if (startMs <= nowMs) {
      startMs = wallTimeToInstant(at2(plusDays(today, 1)), zone)
    }
    return { startMs, endMs: startMs + HOUR_MS, freeze: false, leadMinutes: 60 }
  }
  const dow = new Date(
    Date.UTC(today.year, today.month - 1, today.day),
  ).getUTCDay()
  let startMs = wallTimeToInstant(at2(plusDays(today, (6 - dow + 7) % 7)), zone)
  if (startMs <= nowMs) {
    startMs = wallTimeToInstant(
      at2(plusDays(today, ((6 - dow + 7) % 7) + 7)),
      zone,
    )
  }
  return {
    startMs,
    endMs: startMs + 4 * HOUR_MS,
    freeze: true,
    leadMinutes: 60,
  }
}

// ref: 4b3fb78e6502
