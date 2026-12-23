import { afterEach, describe, expect, it, vi } from 'vitest'
import { removeSiteDomain } from './pagesSites'

describe('removeSiteDomain', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('patches the app domains with remove and remove_dns', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(new Response('{}', { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    const left = await removeSiteDomain('docs', 'a.example.com')
    expect(left).toEqual([])
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/apps/docs/domains')
    expect(init.method).toBe('PATCH')
    expect(JSON.parse(init.body as string)).toEqual({
      remove: ['a.example.com'],
      remove_dns: true,
    })
  })

  it('returns DNS records left in place', async () => {
    const body = JSON.stringify({
      dns_results: [
        { domain: 'a.example.com', dns: 'deleted' },
        { domain: 'a.example.com', dns: 'left_in_place', message: 'kept' },
      ],
    })
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response(body, { status: 200 })),
    )
    const left = await removeSiteDomain('docs', 'a.example.com')
    expect(left).toHaveLength(1)
    expect(left[0]?.dns).toBe('left_in_place')
  })

  it('throws on a failed removal', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(new Response('{"error":"nope"}', { status: 400 })),
    )
    await expect(removeSiteDomain('docs', 'a.example.com')).rejects.toThrow()
  })
})
