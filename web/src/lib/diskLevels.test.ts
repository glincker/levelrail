import { describe, expect, it } from 'vitest'
import { diskState } from './diskLevels'

describe('diskState', () => {
  it('maps used percent to a state', () => {
    expect(diskState(10, 80, 90)).toBe('ok')
    expect(diskState(85, 80, 90)).toBe('warn')
    expect(diskState(99, 80, 90)).toBe('fault')
  })
})
