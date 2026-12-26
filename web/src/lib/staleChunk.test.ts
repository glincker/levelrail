import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reloadIfStale } from './staleChunk'

beforeEach(() => sessionStorage.clear())
afterEach(() => vi.unstubAllGlobals())

const answer = (res: Promise<Response>) =>
  vi.stubGlobal(
    'fetch',
    vi.fn(() => res),
  )

describe('reloadIfStale', () => {
  it('reloads once while the server answers', async () => {
    answer(Promise.resolve(new Response('ok')))
    const reload = vi.fn()
    expect(await reloadIfStale(reload)).toBe(true)
    expect(await reloadIfStale(reload)).toBe(false)
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('leaves the page alone when the server is unreachable', async () => {
    answer(Promise.reject(new TypeError('Failed to fetch')))
    const reload = vi.fn()
    expect(await reloadIfStale(reload)).toBe(false)
    expect(reload).not.toHaveBeenCalled()
  })
})
