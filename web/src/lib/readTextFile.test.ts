import { describe, expect, it, vi } from 'vitest'
import { readTextFile } from './readTextFile'

describe('readTextFile', () => {
  it('returns the text, or why it cannot', async () => {
    const good = new File(['a: 1\n'], 'a.yml')
    expect(await readTextFile(good)).toEqual({ ok: true, text: 'a: 1\n' })
    expect(await readTextFile(good, 2)).toEqual({
      ok: false,
      reason: 'tooLarge',
    })
    for (const bytes of [new Uint8Array([0xff, 0xfe]), new Uint8Array([0])]) {
      expect(await readTextFile(new File([bytes], 'a.bin'))).toEqual({
        ok: false,
        reason: 'binary',
      })
    }
    vi.spyOn(good, 'arrayBuffer').mockRejectedValue(new Error('gone'))
    expect(await readTextFile(good)).toEqual({
      ok: false,
      reason: 'unreadable',
    })
  })
})
