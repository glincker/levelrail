import { describe, expect, it } from 'vitest'
import { optionalDomainField } from './createAppFromGit'

describe('optionalDomainField', () => {
  it('submits the bare host of a pasted URL', () => {
    expect(optionalDomainField.parse(' https://App.example.com/ ')).toBe(
      'app.example.com',
    )
    expect(optionalDomainField.parse('')).toBe('')
  })
  it('still refuses a bad name', () => {
    expect(optionalDomainField.safeParse('https://nodot/').success).toBe(false)
  })
})
