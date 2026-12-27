import { describe, expect, it } from 'vitest'
import { envKeyProblem } from './formChecks'

describe('envKeyProblem', () => {
  it('flags a pasted assignment only', () => {
    expect(envKeyProblem('NODE_ENV')).toBeNull()
    expect(envKeyProblem('NODE_ENV=production')).toBe('envKey.equals')
  })
})
