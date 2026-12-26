import { describe, expect, it } from 'vitest'
import { dnsValueProblem } from './dnsRecordDraft'

describe('dnsValueProblem', () => {
  it('checks the value against the record type', () => {
    expect(dnsValueProblem('A', 'app.example.com')).toBe('a')
    expect(dnsValueProblem('A', '203.0.113.5')).toBeNull()
    expect(dnsValueProblem('MX', 'mail.example.com')).toBe('mx')
  })
})
