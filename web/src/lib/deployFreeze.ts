import type { DeployFreezeInput } from '../queries/deployFreezes'

export type FreezeProblem =
  'name' | 'window' | 'weekdays' | 'time' | 'duration' | 'environment' | 'apps'

export function freezeProblem(f: DeployFreezeInput): FreezeProblem | null {
  if (f.name.trim() === '') return 'name'
  if (f.kind === 'once') {
    const s = Date.parse(f.starts_at ?? '')
    const e = Date.parse(f.ends_at ?? '')
    if (Number.isNaN(s) || Number.isNaN(e) || e <= s) return 'window'
  } else {
    if (!f.weekdays || f.weekdays.length === 0) return 'weekdays'
    if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(f.start_time ?? '')) return 'time'
    if (!f.duration_minutes || f.duration_minutes < 1) return 'duration'
  }
  if (f.scope === 'environment' && !(f.environment ?? '').trim())
    return 'environment'
  if (f.scope === 'apps' && (f.apps ?? []).length === 0) return 'apps'
  return null
}

// datetime-local values have no zone, so they are read as the browser's local time.
export function toLocalInput(iso?: string): string {
  const d = new Date(iso ?? '')
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

export function fromLocalInput(v: string): string {
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? '' : d.toISOString()
}

export type FreezePreset = 'tomorrow' | 'weekend' | 'next24' | 'custom'

// Local-time windows; the weekend one starts now when Friday 18:00 has passed.
export function presetWindow(
  preset: Exclude<FreezePreset, 'custom'>,
  now: Date,
): { start: Date; end: Date } {
  const start = new Date(now)
  start.setSeconds(0, 0)
  if (preset === 'next24') {
    return { start, end: new Date(start.getTime() + 24 * 3600 * 1000) }
  }
  if (preset === 'tomorrow') {
    const end = new Date(start)
    end.setDate(end.getDate() + 1)
    end.setHours(9, 0, 0, 0)
    return { start, end }
  }
  const end = new Date(start)
  end.setDate(end.getDate() + ((1 - end.getDay() + 7) % 7))
  end.setHours(9, 0, 0, 0)
  if (end <= start) end.setDate(end.getDate() + 7)
  const friday = new Date(end)
  friday.setDate(friday.getDate() - 3)
  friday.setHours(18, 0, 0, 0)
  return { start: friday > start ? friday : start, end }
}

export function parseApps(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((a) => a.trim())
    .filter((a) => a !== '')
}

// ref: bd09d0f1f011
