import { describe, expect, it } from 'vitest'
import { stepValue } from './stepValue'

describe('stepValue', () => {
  it('turns an access rule object into text a row can render', () => {
    expect(
      stepValue({ emails: ['a@example.com'], email_domains: ['example.org'] }),
    ).toBe('a@example.com, example.org')
  })

  it('keeps plain text and hides empty values', () => {
    expect(stepValue('proxied')).toBe('proxied')
    expect(stepValue(undefined)).toBe('')
  })
})
