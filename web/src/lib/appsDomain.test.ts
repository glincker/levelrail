import { describe, expect, it } from 'vitest'
import { appsDomainFrom, suggestedAppsDomains } from './appsDomain'

describe('apps domain', () => {
  it('finds the domain in what people paste', () => {
    expect(appsDomainFrom(' https://Apps.Example.com:8443/path?q=1 ')).toBe(
      'apps.example.com',
    )
    expect(appsDomainFrom('*.example.com')).toBe('example.com')
    for (const bad of ['', 'localhost', '203.0.113.10', 'not a domain'])
      expect(appsDomainFrom(bad)).toBeNull()
  })

  it('suggests a sibling only for a real public name', () => {
    expect(suggestedAppsDomains('panel.example.com')).toEqual([
      'apps.example.com',
    ])
    expect(suggestedAppsDomains('203-0-113-10.sslip.io')).toEqual([])
    expect(suggestedAppsDomains('203.0.113.10')).toEqual([])
    expect(suggestedAppsDomains(undefined)).toEqual([])
  })
})
