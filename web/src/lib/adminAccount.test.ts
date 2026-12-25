import { describe, expect, it } from 'vitest'
import {
  MAX_USERNAME_BYTES,
  generatePassword,
  usernameProblem,
} from './adminAccount'
import { scorePassword } from './passwordStrength'

describe('usernameProblem', () => {
  it.each([
    ['', null],
    ['admin', null],
    [' admin ', null],
    ['jos\u00e9@example.com', null],
    ['two words', 'characters'],
    ['ad\u200bmin', 'characters'],
    ['a'.repeat(MAX_USERNAME_BYTES), null],
    ['a'.repeat(MAX_USERNAME_BYTES + 1), 'long'],
  ])('%j -> %j', (value, want) => {
    expect(usernameProblem(value)).toBe(want)
  })
})

describe('generatePassword', () => {
  it('is strong and different each time', () => {
    const made = Array.from({ length: 20 }, generatePassword)
    expect(new Set(made).size).toBe(made.length)
    expect(made.every((pw) => scorePassword(pw) === 4)).toBe(true)
  })
})
