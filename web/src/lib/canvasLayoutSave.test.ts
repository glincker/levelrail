import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createSaveBatcher, shouldUploadLocal } from './canvasLayoutSave'

describe('createSaveBatcher', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('sends one patch with only the moved ids after the quiet period', () => {
    const send = vi.fn()
    const b = createSaveBatcher(send, 100)
    b.add('app:a', { x: 1, y: 2 })
    vi.advanceTimersByTime(60)
    b.add('app:b', { x: 3, y: 4 })
    b.add('app:a', { x: 5, y: 6 })
    vi.advanceTimersByTime(99)
    expect(send).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(send).toHaveBeenCalledTimes(1)
    expect(send).toHaveBeenCalledWith({
      'app:a': { x: 5, y: 6 },
      'app:b': { x: 3, y: 4 },
    })
  })

  it('cancel drops pending moves and flush sends early', () => {
    const send = vi.fn()
    const b = createSaveBatcher(send, 100)
    b.add('app:a', { x: 1, y: 1 })
    b.cancel()
    vi.advanceTimersByTime(500)
    expect(send).not.toHaveBeenCalled()
    b.add('app:a', { x: 2, y: 2 })
    b.flush()
    expect(send).toHaveBeenCalledTimes(1)
  })
})

describe('shouldUploadLocal', () => {
  it('seeds only an empty server row', () => {
    const p = { 'app:a': { x: 1, y: 1 } }
    expect(shouldUploadLocal({}, p)).toBe(true)
    expect(shouldUploadLocal(p, p)).toBe(false)
    expect(shouldUploadLocal({}, {})).toBe(false)
  })
})
