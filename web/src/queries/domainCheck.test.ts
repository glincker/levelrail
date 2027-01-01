import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { domainCheckQueryOptions, recheckDomain } from './domainCheck'

describe('domain check freshness', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('loads the cached answer and forces a lookup only on recheck', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ status: 'connected' }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()

    await client.fetchQuery(domainCheckQueryOptions('web', 'a.example.com'))
    await recheckDomain(client, 'web', 'a.example.com')
    await recheckDomain(client, '', 'a.example.com')

    expect(fetchMock.mock.calls).toEqual([
      [
        '/api/v1/apps/web/domains/a.example.com/check',
        { signal: expect.any(AbortSignal) as AbortSignal },
      ],
      [
        '/api/v1/apps/web/domains/a.example.com/check?refresh=true',
        { signal: expect.any(AbortSignal) as AbortSignal },
      ],
      [
        '/api/v1/domains/a.example.com/dns-check?refresh=true',
        { signal: expect.any(AbortSignal) as AbortSignal },
      ],
    ])
  })

  it('runs at most four checks at once', async () => {
    let inFlight = 0
    let peak = 0
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        peak = Math.max(peak, ++inFlight)
        await new Promise((resolve) => setTimeout(resolve, 0))
        inFlight--
        return new Response(JSON.stringify({ status: 'connected' }))
      }),
    )
    const client = new QueryClient()

    await Promise.all(
      Array.from({ length: 20 }, (_, i) =>
        client.fetchQuery(domainCheckQueryOptions('web', `d${i}.example.com`)),
      ),
    )

    expect(peak).toBe(4)
  })
})
