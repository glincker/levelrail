import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchDatabases } from './databases'

afterEach(() => vi.unstubAllGlobals())

describe('fetchDatabases', () => {
  it('follows full pages so a large install is not cut off', async () => {
    const urls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        const count = urls.length === 1 ? 500 : 2
        const body = Array.from({ length: count }, (_, i) => ({
          name: `db-${String(urls.length)}-${String(i)}`,
        }))
        return Promise.resolve(
          new Response(JSON.stringify(body), {
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    expect(await fetchDatabases()).toHaveLength(502)
    expect(urls).toEqual([
      '/api/v1/databases',
      '/api/v1/databases?limit=500&offset=500',
    ])
  })
})
