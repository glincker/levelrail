export const DRIFT_ALERT_KEYS = {
  enabled: 'cloudflare.drift_alert_enabled',
  minTotal: 'cloudflare.drift_alert_min_total',
  kinds: 'cloudflare.drift_alert_critical_kinds',
  cooldown: 'cloudflare.drift_alert_cooldown_mins',
} as const

export const DRIFT_KINDS = ['dns', 'tunnel', 'access'] as const

function envInt(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isInteger(n) && n > 0 ? n : fallback
}

// Mirrors the registry ranges; env lets a deployment widen them without a rebuild.
export const MIN_TOTAL_MAX = envInt(
  import.meta.env.VITE_CF_DRIFT_ALERT_MAX_TOTAL,
  1000,
)
export const COOLDOWN_MAX = envInt(
  import.meta.env.VITE_CF_DRIFT_ALERT_MAX_COOLDOWN_MINS,
  1440,
)

// ref: 1b0a9864e7e1
