import type { StuckReport } from '../queries/stuck'

/** A report to surface: not ready, and for a reason beyond "no status recorded yet". */
export function isStuckReportActionable(report: StuckReport | undefined) {
  if (!report || report.ready) return false
  return (
    report.causes.length === 0 ||
    report.causes.some((c) => c.code !== 'NOT_RECONCILED_YET')
  )
}

// ref: 12c93d8df83b
