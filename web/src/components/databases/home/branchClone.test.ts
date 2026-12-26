import { describe, expect, it } from 'vitest'
import { cloneConsistency } from './branchClone'

describe('cloneConsistency', () => {
  it('reads the consistency level and keeps other text', () => {
    expect(cloneConsistency('consistency=none')).toBe('none')
    expect(cloneConsistency('other reason')).toBe('other reason')
    expect(cloneConsistency('')).toBeNull()
  })
})
