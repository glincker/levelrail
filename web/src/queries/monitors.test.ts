import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { fetchMonitorResults, fetchMonitors } from './monitors'

function answer(status: number, error: string) {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockImplementation(() =>
        Promise.resolve(new Response(JSON.stringify({ error }), { status })),
      ),
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('monitor reads', () => {
  it.each([
    ['list', () => fetchMonitors()],
    ['results', () => fetchMonitorResults('m1')],
  ])('%s throws ApiError with the server text', async (_name, run) => {
    for (const status of [401, 500]) {
      answer(status, 'server says why')
      const err: unknown = await run().catch((e: unknown) => e)
      expect(err).toBeInstanceOf(ApiError)
      expect(err).toMatchObject({ status, message: 'server says why' })
    }
  })

  it('hides the list when monitors are off', async () => {
    for (const status of [404, 501]) {
      answer(status, 'off')
      await expect(fetchMonitors()).resolves.toBeNull()
    }
  })
})
