import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { fetchAnalysisReport, fetchAnalysisReports } from './analysisReports'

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

describe('analysis report reads', () => {
  it.each([
    ['list', () => fetchAnalysisReports('web')],
    ['detail', () => fetchAnalysisReport('r1')],
  ])('%s throws ApiError with the server text', async (_name, run) => {
    for (const status of [401, 500]) {
      answer(status, 'server says why')
      const err: unknown = await run().catch((e: unknown) => e)
      expect(err).toBeInstanceOf(ApiError)
      expect(err).toMatchObject({ status, message: 'server says why' })
    }
  })

  it('is empty when analysis is off', async () => {
    for (const status of [404, 501]) {
      answer(status, 'off')
      await expect(fetchAnalysisReports('web')).resolves.toEqual([])
      await expect(fetchAnalysisReport('r1')).resolves.toBeNull()
    }
  })
})
