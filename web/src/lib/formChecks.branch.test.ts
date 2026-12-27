import { describe, expect, it } from 'vitest'
import { branchNameProblem } from './formChecks'

describe('branchNameProblem', () => {
  it('mirrors the server branch rule', () => {
    for (const ok of ['', 'main', ' feat/x_1 ', 'release/v1.2']) {
      expect(branchNameProblem(ok)).toBeNull()
    }
    for (const bad of ['my branch', '-x', 'a..b', 'a:b', 'a\\b']) {
      expect(branchNameProblem(bad)).toBe('branch.format')
    }
  })
})
