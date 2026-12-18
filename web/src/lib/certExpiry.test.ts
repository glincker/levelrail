import { describe, expect, it } from 'vitest'
import type { CertificateCenterRow } from './certificateCenter'
import { expiryChipTone, sortCertRows } from './certExpiry'

const NOW = Date.parse('2026-12-18T00:00:00Z')
const day = (n: number) => new Date(NOW + n * 86_400_000).toISOString()

function row(
  domain: string,
  n?: number,
  failing = false,
): CertificateCenterRow {
  return {
    domain,
    cert:
      n === undefined
        ? undefined
        : ({
            domain,
            not_after: day(n),
            acme_failure: failing ? { at: day(-1) } : undefined,
          } as CertificateCenterRow['cert']),
  }
}

describe('certExpiry', () => {
  it('maps days to chip tones at the thresholds', () => {
    expect(expiryChipTone(-1, 21, 7)).toBe('expired')
    expect(expiryChipTone(7, 21, 7)).toBe('critical')
    expect(expiryChipTone(21, 21, 7)).toBe('warn')
    expect(expiryChipTone(22, 21, 7)).toBe('ok')
  })

  it('pins expired and failing first, then soonest expiry, undated last', () => {
    const sorted = sortCertRows(
      [
        row('late', 90),
        row('none'),
        row('soon', 5),
        row('failing', 60, true),
        row('dead', -3),
      ],
      NOW,
    ).map((r) => r.domain)
    expect(sorted).toEqual(['dead', 'failing', 'soon', 'late', 'none'])
  })
})
