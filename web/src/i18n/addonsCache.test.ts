import { afterEach, describe, expect, it, vi } from 'vitest'
import { loadInstalledAddons, resetAddonCache } from './addons'

function stubStatus(statuses: number[], body: unknown = []) {
  const fetchMock = vi.fn(() => {
    const status = statuses.shift() ?? 200
    return Promise.resolve(
      status === 200 ? Response.json(body) : new Response('', { status }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('installed add-ons cache', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    resetAddonCache()
  })

  it('remembers a 404 for the session instead of asking again', async () => {
    const fetchMock = stubStatus([404, 200])
    expect(await loadInstalledAddons()).toBeNull()
    expect(await loadInstalledAddons()).toBeNull()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('asks again after the cache is reset', async () => {
    const fetchMock = stubStatus([404, 404])
    await loadInstalledAddons()
    resetAddonCache()
    await loadInstalledAddons()
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('does not cache a signed-out or server error answer', async () => {
    const fetchMock = stubStatus(
      [401, 500, 200],
      [{ kind: 'language', id: 'lang-it', version: '1' }],
    )
    expect(await loadInstalledAddons()).toBeNull()
    expect(await loadInstalledAddons()).toBeNull()
    expect(await loadInstalledAddons()).toHaveLength(1)
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })
})
