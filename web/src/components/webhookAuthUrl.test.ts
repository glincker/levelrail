import { describe, expect, it } from 'vitest'
import { isMaskedTarget, withAuthToken } from './webhookAuthUrl'

describe('withAuthToken', () => {
  it('adds the token as an encoded fragment', () => {
    expect(withAuthToken(' https://h.example/x ', 'a+b#c')).toBe(
      'https://h.example/x#auth=a%2Bb%23c',
    )
  })

  it('replaces an earlier fragment', () => {
    expect(withAuthToken('https://h.example/x#auth=old', 'new')).toBe(
      'https://h.example/x#auth=new',
    )
  })

  it('keeps the stored value when the token is blank', () => {
    expect(withAuthToken('https://h.example/(hidden)', '  ')).toBe(
      'https://h.example/(hidden)',
    )
    expect(isMaskedTarget('https://h.example/(hidden)')).toBe(true)
  })
})
