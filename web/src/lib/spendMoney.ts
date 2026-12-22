export const MICROS_PER_UNIT = 1_000_000

// The API sends money as decimal strings with up to six places; this keeps whole micros so no float drift reaches a comparison.
export function decimalToMicros(raw: string): number | null {
  const m = /^(-?)(\d{1,12})(?:\.(\d{1,6}))?$/.exec(raw.trim())
  if (!m) return null
  const micros =
    Number(m[2]) * MICROS_PER_UNIT + Number((m[3] ?? '').padEnd(6, '0'))
  return m[1] ? -micros : micros
}

export function microsToDecimal(micros: number): string {
  const whole = Math.trunc(micros / MICROS_PER_UNIT)
  const frac = String(Math.abs(micros % MICROS_PER_UNIT))
    .padStart(6, '0')
    .replace(/0+$/, '')
  return frac ? `${whole}.${frac}` : String(whole)
}

export const HOURS_PER_MONTH = 730

// Provider sizes list a monthly price; the hourly figure is that over a standard month.
export function hourlyFromMonthly(monthlyMicros: number): number {
  return Math.round(monthlyMicros / HOURS_PER_MONTH)
}

// ref: 8a33d12b6d0c
