import type { ServiceHealth, ServiceProbe } from '../types/appDetail'
import type { ProbeAttempt } from '../types/probeAttempt'

const isHttp = (p: ServiceProbe) => !p.tcp && !p.exec?.length

/** The path and status of the last failed probe, only while the app still checks that path. */
export function failedHealthProbe(
  readiness: ServiceProbe | null | undefined,
  probes: ProbeAttempt[] | undefined,
): { path: string; status: number } | null {
  if (!readiness || !isHttp(readiness) || !readiness.path) return null
  const last = probes?.filter((p) => !p.success && p.status_code).at(-1)
  if (!last?.status_code || !last.target.endsWith(readiness.path)) return null
  return { path: readiness.path, status: last.status_code }
}

// Liveness and startup on the same path would fail the same way, so they change together.
function mapProbes(
  health: ServiceHealth | null | undefined,
  path: string,
  change: (p: ServiceProbe) => ServiceProbe | null,
): ServiceHealth {
  const next = (p: ServiceProbe | null | undefined) =>
    p && isHttp(p) && p.path === path ? change(p) : p
  return {
    ...health,
    readiness: next(health?.readiness),
    liveness: next(health?.liveness),
    startup: next(health?.startup),
  }
}

export function healthWithPath(
  health: ServiceHealth | null | undefined,
  from: string,
  to: string,
): ServiceHealth {
  return mapProbes(health, from, (p) => ({ ...p, path: to }))
}

export function healthWithoutPath(
  health: ServiceHealth | null | undefined,
  path: string,
): ServiceHealth {
  return mapProbes(health, path, () => null)
}
