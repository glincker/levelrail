import type { DiagnoseRecord, DiagnoseReport } from '../queries/domainDiagnose'

export const CHECK_ALL_PARALLEL = 4
const PENDING_TTL = 300

export type CheckAllResult =
  { domain: string; report: DiagnoseReport } | { domain: string; error: string }

export async function checkAll(
  domains: string[],
  check: (domain: string) => Promise<DiagnoseReport>,
  onResult: (result: CheckAllResult) => void,
  signal: AbortSignal,
): Promise<void> {
  const queue = [...domains]
  const worker = async () => {
    for (let d = queue.shift(); d && !signal.aborted; d = queue.shift()) {
      let result: CheckAllResult
      try {
        result = { domain: d, report: await check(d) }
      } catch (e) {
        result = {
          domain: d,
          error: e instanceof Error ? e.message : String(e),
        }
      }
      if (!signal.aborted) onResult(result)
    }
  }
  await Promise.all(Array.from({ length: CHECK_ALL_PARALLEL }, worker))
}

/** failureReason is undefined for a ready domain. */
export function failureReason(result: CheckAllResult): string | undefined {
  if ('error' in result) return result.error
  if (result.report.status !== 'problems') return undefined
  const bad = result.report.checks.find((c) => c.state === 'fail')
  return bad?.cause || bad?.detail || bad?.title || result.report.status
}

export function pendingRecords(results: CheckAllResult[]): DiagnoseRecord[] {
  return results.flatMap((r) =>
    'report' in r &&
    r.report.checks.some((c) => c.state === 'fail' && c.id.startsWith('dns.'))
      ? (r.report.records ?? [])
      : [],
  )
}

const dotted = (s: string) => `${s.replace(/\.$/, '')}.`

export function recordsZoneText(records: DiagnoseRecord[]): string {
  return records
    .map((r) => {
      const value = r.type === 'CNAME' ? dotted(r.value) : r.value
      return `${dotted(r.name)}\t${PENDING_TTL}\tIN\t${r.type}\t${value}`
    })
    .join('\n')
}
