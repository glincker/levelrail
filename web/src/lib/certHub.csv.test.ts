import { describe, expect, it } from 'vitest'
import { certCsvRows } from './certHub'

describe('certCsvRows', () => {
  it('keeps a domain whose certificate was never issued', () => {
    const rows = certCsvRows(
      ['Domain', 'App', 'Issuer', 'Expires', 'Status'],
      [
        {
          domain: 'a.example.com',
          appName: 'web',
          acmeFailure: { message: 'refused' } as never,
        },
      ],
    )
    expect(rows[1]).toEqual(['a.example.com', 'web', '', '', 'not_issued'])
  })
})
