import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './apiError'
import { runFormBulk, type FormBulkAction } from './formBulk'

async function run(
  action: FormBulkAction,
  fail: Record<number, Error>,
  read: () => Promise<{ spam: boolean } | null> = () => Promise.resolve(null),
) {
  const send = vi.fn((id: number) => {
    const error = fail[id]
    return error ? Promise.reject(error) : Promise.resolve()
  })
  const out = await runFormBulk(
    action,
    [1, 2, 3],
    { send, read },
    () => true,
    () => {},
  )
  return { ...out, send, states: out.results.map((r) => r.state) }
}

describe('runFormBulk', () => {
  it('counts a 404 on delete as already gone, not deleted', async () => {
    const { states } = await run('delete', { 2: new ApiError(404, 'gone') })
    expect(states).toEqual(['done', 'gone', 'done'])
  })

  it.each([401, 403, 429])('stops sending after a %i', async (status) => {
    const { states, send, stopped } = await run('delete', {
      1: new ApiError(status, 'no'),
    })
    expect(states).toEqual(['refused', 'notSent', 'notSent'])
    expect(send).toHaveBeenCalledTimes(1)
    expect(stopped).not.toBeNull()
  })

  it('reads again after an unclear answer and never claims a delete', async () => {
    const lost = { 1: new TypeError('network') }
    expect((await run('delete', lost)).states[0]).toBe('gone')
    const there = () => Promise.resolve({ spam: false })
    expect((await run('delete', lost, there)).states[0]).toBe('unclear')
    const unreadable = () => Promise.reject(new TypeError('down'))
    expect((await run('delete', lost, unreadable)).states[0]).toBe('unclear')
  })

  it('confirms a mark by reading the flag', async () => {
    const lost = { 1: new ApiError(500, 'boom') }
    const flagged = () => Promise.resolve({ spam: true })
    expect((await run('spam', lost, flagged)).states[0]).toBe('done')
    expect((await run('unspam', lost, flagged)).states[0]).toBe('unclear')
  })

  it('sends nothing once the run is abandoned', async () => {
    const send = vi.fn(() => Promise.resolve())
    const out = await runFormBulk(
      'delete',
      [1, 2],
      { send, read: () => Promise.resolve(null) },
      () => false,
      () => {},
    )
    expect(send).not.toHaveBeenCalled()
    expect(out.results.map((r) => r.state)).toEqual(['notSent', 'notSent'])
  })
})
