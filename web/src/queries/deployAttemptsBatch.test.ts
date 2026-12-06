import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchDeployAttemptsCoalesced } from './deployAttemptsBatch'

describe('fetchDeployAttemptsCoalesced', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shares one request and rejects an app the server left out', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ apps: { web: [{ id: 'a' }] } }), {
        status: 200,
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const results = await Promise.allSettled([
      fetchDeployAttemptsCoalesced('web'),
      fetchDeployAttemptsCoalesced('hidden'),
      fetchDeployAttemptsCoalesced('web'),
    ])
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps-deploy-attempts?names=hidden,web',
    )
    expect(results.map((r) => r.status)).toEqual([
      'fulfilled',
      'rejected',
      'fulfilled',
    ])
  })
})
