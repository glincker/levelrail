import { describe, expect, it, vi } from 'vitest'
import type { DiagnoseReport } from '../queries/domainDiagnose'
import {
  CHECK_ALL_PARALLEL,
  checkAll,
  failureReason,
  pendingRecords,
  recordsZoneText,
  type CheckAllResult,
} from './domainCheckAll'

const report = (domain: string, ok: boolean): DiagnoseReport => ({
  domain,
  checked_at: '',
  status: ok ? 'healthy' : 'problems',
  probed: true,
  checks: [
    {
      id: 'dns.resolves',
      title: 'DNS resolves',
      state: ok ? 'pass' : 'fail',
      tier: 1,
      cause: ok ? undefined : 'no record',
    },
  ],
  records: [{ name: domain, type: 'CNAME', value: 'host.example.net' }],
})

describe('checkAll', () => {
  it('caps parallel calls, reports reasons and leaves ready domains out', async () => {
    let active = 0
    const peak = vi.fn()
    const results: CheckAllResult[] = []
    const names = ['a.io', 'b.io', 'c.io', 'd.io', 'e.io', 'f.io', 'ok.io']
    await checkAll(
      names,
      async (d) => {
        peak(++active)
        await Promise.resolve()
        active--
        if (d === 'a.io') throw new Error('boom')
        return report(d, d === 'ok.io')
      },
      (r) => results.push(r),
      new AbortController().signal,
    )
    expect(Math.max(...peak.mock.calls.map(([n]) => n as number))).toBe(
      CHECK_ALL_PARALLEL,
    )
    expect(results).toHaveLength(names.length)
    expect(results.map(failureReason)).toContain('boom')
    expect(results.map(failureReason)).toContain('no record')
    const text = recordsZoneText(pendingRecords(results))
    expect(text).toContain('b.io.\t300\tIN\tCNAME\thost.example.net.')
    expect(text).not.toContain('ok.io')
  })
})
