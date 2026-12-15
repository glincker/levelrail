import { describe, expect, it } from 'vitest'
import { isIPv4, isIPv6, validateDraft } from './dnsValidate'

describe('dnsValidate', () => {
  it('checks address shapes', () => {
    expect(isIPv4('203.0.113.10')).toBe(true)
    expect(isIPv4('256.0.0.1')).toBe(false)
    expect(isIPv6('2001:db8::1')).toBe(true)
    expect(isIPv6('2001:db8:::1')).toBe(false)
  })

  it('names the failing field', () => {
    const d = { type: 'A', name: '@', content: 'nope', priority: '' }
    expect(validateDraft(d)).toEqual({ field: 'content', error: 'ipv4' })
    expect(validateDraft({ ...d, content: '203.0.113.1' })).toBeNull()
    expect(
      validateDraft({ ...d, type: 'MX', content: 'mail.example.com' }),
    ).toEqual({
      field: 'priority',
      error: 'priority',
    })
  })
})
