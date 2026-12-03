import { describe, expect, it } from 'vitest'
import { securityTone } from './securityScore'

describe('securityTone', () => {
  it('maps scores to tones at the cut-offs', () => {
    expect(securityTone(90, 80, 50)).toBe('success')
    expect(securityTone(80, 80, 50)).toBe('success')
    expect(securityTone(79, 80, 50)).toBe('warning')
    expect(securityTone(50, 80, 50)).toBe('warning')
    expect(securityTone(49, 80, 50)).toBe('danger')
  })
})
