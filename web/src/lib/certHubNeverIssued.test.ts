import { describe, expect, it } from 'vitest'
import type { Domain } from '../queries/domains'
import { sortCertRows } from './certExpiry'
import { isAtRisk } from './certHub'
import { mergeCertificateCenterRows } from './certificateCenter'

const failure = {
  error: 'connection refused',
  renewal: false,
  at: '2026-12-01T00:00:00Z',
  reason: 'unreachable',
  action: 'open_port_80',
}

const domain = (name: string, extra: Partial<Domain> = {}) =>
  ({ domain: name, service_name: 'web', ...extra }) as Domain

describe('never issued certificates', () => {
  it('are at risk and listed first when the first attempt failed', () => {
    const rows = mergeCertificateCenterRows(
      [
        domain('a.example.com'),
        domain('b.example.com', {
          acme_failure: failure as Domain['acme_failure'],
        }),
      ],
      [],
    )
    expect(rows.map(isAtRisk)).toEqual([false, true])
    expect(sortCertRows(rows)[0]?.domain).toBe('b.example.com')
  })

  it('ignore a failure recorded for a proxy owned host', () => {
    const [row] = mergeCertificateCenterRows(
      [
        domain('p.example.com', {
          tls_owner: 'proxy',
          acme_failure: failure as Domain['acme_failure'],
        }),
      ],
      [],
    )
    expect(row?.acmeFailure).toBeUndefined()
  })
})
