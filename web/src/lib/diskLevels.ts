// Used-percent levels for the data directory gauge; no server setting exists yet, so the env seeds them.
function level(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 && n <= 100 ? n : fallback
}

export const DISK_WARN_PERCENT = level(
  import.meta.env.VITE_DISK_WARN_PERCENT,
  80,
)
export const DISK_FAULT_PERCENT = level(
  import.meta.env.VITE_DISK_FAULT_PERCENT,
  90,
)

export function diskState(
  usedPercent: number,
  warn = DISK_WARN_PERCENT,
  fault = DISK_FAULT_PERCENT,
): 'ok' | 'warn' | 'fault' {
  if (usedPercent >= fault) return 'fault'
  if (usedPercent >= warn) return 'warn'
  return 'ok'
}
