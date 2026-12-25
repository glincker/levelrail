import type { HealthPresetTiming } from '../queries/healthPresets'
import type { ServiceHealth } from '../types/appDetail'

// Placeholder and one click prefill only. Create forms start with the check
// off, so a path is never guessed for the user.
export const HEALTH_CHECK_DEFAULT_PATH = '/healthz'

const NS_PER_SECOND = 1_000_000_000
const READINESS_INTERVAL_NS = 5 * NS_PER_SECOND
const READINESS_TIMEOUT_NS = 2 * NS_PER_SECOND
const LIVENESS_INTERVAL_NS = 30 * NS_PER_SECOND
const LIVENESS_FAILURES = 3

export function healthCheckFrom(
  enabled: boolean,
  path: string,
): ServiceHealth | undefined {
  if (!enabled) return undefined
  const trimmed = path.trim()
  return {
    readiness: {
      path: trimmed,
      interval: READINESS_INTERVAL_NS,
      timeout: READINESS_TIMEOUT_NS,
    },
    liveness: {
      path: trimmed,
      interval: LIVENESS_INTERVAL_NS,
      failures: LIVENESS_FAILURES,
    },
  }
}

export interface ProbeTimingDefaults {
  intervalSeconds: string
  timeoutSeconds: string
  failures: string
}

// Readiness gates one deploy's cutover (short interval/timeout, no
// failure count); liveness restarts a hung container (longer interval,
// a few failures first). Seconds-string form of the constants above, for
// prefilling the editor's form fields in one click.
export function probeTimingDefaults(
  kind: 'readiness' | 'liveness',
): ProbeTimingDefaults {
  if (kind === 'liveness') {
    return {
      intervalSeconds: String(LIVENESS_INTERVAL_NS / NS_PER_SECOND),
      timeoutSeconds: '',
      failures: String(LIVENESS_FAILURES),
    }
  }
  return {
    intervalSeconds: String(READINESS_INTERVAL_NS / NS_PER_SECOND),
    timeoutSeconds: String(READINESS_TIMEOUT_NS / NS_PER_SECOND),
    failures: '',
  }
}

// Catalog timing wins; the local defaults only cover the moment before it loads.
export function presetTiming(
  t: HealthPresetTiming | undefined,
  kind: 'readiness' | 'liveness',
): ProbeTimingDefaults {
  if (!t) return probeTimingDefaults(kind)
  const str = (n: number) => (n > 0 ? String(n) : '')
  return {
    intervalSeconds: str(t.interval_seconds),
    timeoutSeconds: str(t.timeout_seconds),
    failures: str(t.failures),
  }
}
