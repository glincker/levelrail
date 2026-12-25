import { afterEach, describe, expect, it, vi } from 'vitest'
import { evaluateFeatureFlag } from './featureFlags'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('evaluateFeatureFlag', () => {
  it('sends attributes in a header, never in the URL', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response('{"key":"beta","enabled":true}')),
    )
    vi.stubGlobal('fetch', fetchMock)

    await expect(
      evaluateFeatureFlag('beta', {
        environment: 'staging',
        identifier: '',
        attributes: { plan: 'pro' },
      }),
    ).resolves.toBe(true)

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/flags/evaluate/beta?environment=staging',
      { headers: { 'X-Flag-Attributes': 'plan=pro' } },
    )
  })
})
