import { chartPalette } from '@/lib/chartPalette'
import type { ChartMarker } from '@/lib/metricChart'
import type { AppChange } from '@/queries/appChanges'

const DEPLOY_REF = 'deploy:'

/** deployIdOf returns the deploy attempt id a change points at, or null. */
export function deployIdOf(c: AppChange): string | null {
  return c.ref?.startsWith(DEPLOY_REF) ? c.ref.slice(DEPLOY_REF.length) : null
}

/** changeMarkers maps app changes inside [from, to] to chart markers, oldest first. */
export function changeMarkers(
  changes: AppChange[],
  from: number,
  to: number,
  label: (c: AppChange, isDeploy: boolean, at: number) => string,
): ChartMarker[] {
  const out: ChartMarker[] = []
  for (const c of changes) {
    const t = Date.parse(c.at)
    if (Number.isNaN(t) || t < from || t > to) continue
    const id = deployIdOf(c)
    const isDeploy = id !== null
    out.push({
      key: id ?? `${c.at}-${c.kind}-${c.title}`,
      t,
      color: isDeploy
        ? chartPalette.primary
        : c.likely_cause
          ? chartPalette.danger
          : chartPalette.neutral,
      tooltip: label(c, isDeploy, t),
      kind: isDeploy ? 'deploy' : undefined,
    })
  }
  return out.sort((a, b) => a.t - b.t)
}

// ref: bbb50341768a
