import { describe, expect, it } from 'vitest'
import { buildDropPattern, patternProblem } from './dropPattern'

// The generated subset of RE2 used here behaves the same in JavaScript.
const matches = (template: string, line: string) =>
  new RegExp(buildDropPattern(template)).test(line)

describe('buildDropPattern', () => {
  it.each([
    ['cache miss after <num> retries', 'cache miss after 301ms retries'],
    ['job <uuid> done', 'job 123e4567-e89b-12d3-a456-426614174000 done'],
    ['GET /a.b?(x)[1] failed+$', 'GET /a.b?(x)[1] failed+$'],
    ['started at <ts> ok', 'started at Jan  2 15:04:05 ok'],
    ['login password=*** refused', 'login password="a b" refused'],
    ['token [redacted] expired for user', 'token abc123 expired for user'],
    ['peer <ip> closed <token>', 'peer 10.0.0.1:80 closed ab-12_cd'],
  ])('loosens %s', (template, line) => {
    expect(matches(template, line)).toBe(true)
  })

  it('escapes special characters instead of treating them as syntax', () => {
    expect(matches('a.b failed again', 'axb failed again')).toBe(false)
  })

  it('drops half a placeholder left by the template cut', () => {
    const template = `${'x'.repeat(234)} <nu`
    expect(buildDropPattern(template)).toBe('x'.repeat(234))
  })
})

describe('patternProblem', () => {
  it.each([
    ['', 'empty'],
    ['.*', 'tooBroad'],
    ['error', 'tooBroad'],
    ['health check ok|.*', 'tooBroad'],
    ['(?i)[abcdefghij]+', 'tooBroad'],
    ['abcdefgh?', 'tooBroad'],
    ['x'.repeat(1025), 'tooLong'],
  ])('refuses %s', (pattern, problem) => {
    expect(patternProblem(pattern)).toBe(problem)
  })

  it('accepts a pattern with enough fixed text', () => {
    expect(patternProblem('GET /healthz HTTP')).toBeNull()
  })
})
