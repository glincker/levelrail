import { describe, expect, it } from 'vitest'
import { matchesText } from './textMatch'

describe('matchesText', () => {
  it('matches every word in any order across fields', () => {
    expect(matchesText('domain cert', 'Certificates', 'per domain')).toBe(true)
    expect(matchesText('cert billing', 'Certificates', 'per domain')).toBe(
      false,
    )
  })

  it('ignores separators', () => {
    expect(matchesText('mysqlprod', 'mysql-prod')).toBe(true)
    expect(matchesText('prod mysql', 'mysql_prod')).toBe(true)
  })

  it('allows one typo from four letters', () => {
    expect(matchesText('domian', 'Domains')).toBe(true)
    expect(matchesText('certifcate', 'certificate')).toBe(true)
    expect(matchesText('dnz', 'dns')).toBe(false)
  })

  it('matches ids and IPs only as typed', () => {
    expect(matchesText('10.0.0.5', 'node 10.0.0.5')).toBe(true)
    expect(matchesText('10.0.0.5', '10.0.5.0')).toBe(false)
    expect(matchesText('node-1234', 'node-1235')).toBe(false)
    expect(matchesText('a1b2c3', 'srv_a1b2c3')).toBe(true)
  })

  it('treats an empty query as a match and bare punctuation as text', () => {
    expect(matchesText('  ', 'anything')).toBe(true)
    expect(matchesText('*.', '*.example.com')).toBe(true)
    expect(matchesText('*.', 'example.com')).toBe(false)
  })
})
