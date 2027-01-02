import { describe, expect, it } from 'vitest'
import { createLimiter } from './limitConcurrency'

describe('createLimiter', () => {
  it('never runs more than the limit at once', async () => {
    const limit = createLimiter(2)
    let active = 0
    let peak = 0
    const task = async () => {
      peak = Math.max(peak, ++active)
      await Promise.resolve()
      active--
    }
    await Promise.all([1, 2, 3, 4, 5].map(() => limit(task)))
    expect(peak).toBe(2)
  })

  it('skips a task aborted while it waited', async () => {
    const limit = createLimiter(1)
    const gone = new AbortController()
    const first = limit(() => Promise.resolve(1))
    const second = limit(() => Promise.resolve(2), gone.signal)
    gone.abort()
    await expect(first).resolves.toBe(1)
    await expect(second).rejects.toThrow()
    await expect(limit(() => Promise.resolve(3))).resolves.toBe(3)
  })
})
