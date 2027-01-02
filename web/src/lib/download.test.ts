import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { downloadBlob, downloadContent } from './download'

const create = vi.fn<(blob: Blob) => string>(() => 'blob:x')
const revoke = vi.fn()
const saved: { href: string; name: string }[] = []
const spyClick = () => vi.spyOn(HTMLAnchorElement.prototype, 'click')
let click: ReturnType<typeof spyClick>

describe('download', () => {
  beforeEach(() => {
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke })
    click = spyClick().mockImplementation(function (this: HTMLAnchorElement) {
      saved.push({ href: this.href, name: this.download })
    })
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
    create.mockClear()
    revoke.mockClear()
    saved.length = 0
  })

  it('saves the text under the given name and type, then revokes', () => {
    downloadContent('a.yaml', 'k: v', 'text/yaml')
    expect(saved).toEqual([{ href: 'blob:x', name: 'a.yaml' }])
    expect(create.mock.calls[0]?.[0].type).toBe('text/yaml')
    expect(revoke).toHaveBeenCalledWith('blob:x')
  })

  it('revokes when the click throws', () => {
    click.mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(() => downloadBlob('a.txt', new Blob(['a']))).toThrow('blocked')
    expect(revoke).toHaveBeenCalledWith('blob:x')
  })

  it('can revoke later', () => {
    vi.useFakeTimers()
    downloadBlob('a.tar', new Blob(['a']), 60_000)
    expect(revoke).not.toHaveBeenCalled()
    vi.advanceTimersByTime(60_000)
    expect(revoke).toHaveBeenCalledWith('blob:x')
  })
})
