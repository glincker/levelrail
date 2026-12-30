import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { cleanupTokens, createToken, fetchTokens, revokeToken } from './tokens'
import { fetchUnusedReport } from './unusedReport'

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

describe('token and unused report calls', () => {
  it.each([
    ['list', () => fetchTokens()],
    ['create', () => createToken({ name: 'ci', abilities: ['read'] })],
    ['revoke', () => revokeToken('t1')],
    ['cleanup', () => cleanupTokens(30)],
    ['unused report', () => fetchUnusedReport()],
  ])('%s throws ApiError with the server text', async (_name, run) => {
    for (const status of [401, 500]) {
      answer(status, 'server says why')
      const err: unknown = await run().catch((e: unknown) => e)
      expect(err).toBeInstanceOf(ApiError)
      expect(err).toMatchObject({ status, message: 'server says why' })
    }
  })
})
