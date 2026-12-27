import { describe, expect, it } from 'vitest'
import { stripAnsi } from './stripAnsi'

describe('stripAnsi', () => {
  it('removes colour and link codes', () => {
    expect(stripAnsi('\x1b[32mok\x1b[0m done')).toBe('ok done')
    expect(stripAnsi('\x1b]8;;http://x\x07link\x1b]8;;\x07')).toBe('link')
  })

  it('leaves plain brackets alone', () => {
    expect(stripAnsi('plain [32m] text')).toBe('plain [32m] text')
  })
})
