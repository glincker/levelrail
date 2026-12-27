import { afterEach, describe, expect, it, vi } from 'vitest'
import { setDatabaseVersion } from '../queries/databases'

describe('setDatabaseVersion', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends drop_incompatible_params only when asked', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify({ name: 'db' }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    await setDatabaseVersion('db', '17')
    await setDatabaseVersion('db', '17', true)
    expect(fetchMock.mock.calls[0]?.[1]?.body).toBe('{"version":"17"}')
    expect(fetchMock.mock.calls[1]?.[1]?.body).toContain(
      '"drop_incompatible_params":true',
    )
  })
})
