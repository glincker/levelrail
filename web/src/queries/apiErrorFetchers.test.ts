import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { fetchDiagnosticsBundle } from './diagnosticsBundle'
import { fetchNodeResources } from './nodeResources'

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

describe('remaining fetchers', () => {
  it.each([
    ['node resources', () => fetchNodeResources('n1')],
    ['diagnostics bundle', () => fetchDiagnosticsBundle()],
  ])('%s throws ApiError with the server text', async (_name, run) => {
    for (const status of [401, 500]) {
      answer(status, 'server says why')
      const err: unknown = await run().catch((e: unknown) => e)
      expect(err).toBeInstanceOf(ApiError)
      expect(err).toMatchObject({ status, message: 'server says why' })
    }
  })
})
