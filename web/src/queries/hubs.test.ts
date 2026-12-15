import { afterEach, describe, expect, it, vi } from 'vitest'
import { hubStatusFromHealth } from '../lib/hubRegistry'
import { fetchHubs } from './hubs'

function res(body: unknown, status = 200): Response {
  return {
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

afterEach(() => vi.unstubAllGlobals())

describe('hubs endpoint', () => {
  it('reads the {hubs: []} shape', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(res({ hubs: [] })))
    expect(await fetchHubs()).toEqual({ hubs: [] })
  })

  it('falls back quietly on 404', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(res({}, 404)))
    expect(await fetchHubs()).toBeNull()
  })

  it('maps degraded, ok and disconnected rows', () => {
    const row = { id: 'cloudflare', connected: true }
    expect(hubStatusFromHealth({ ...row, status: 'degraded' })).toBe('degraded')
    expect(hubStatusFromHealth({ ...row, status: 'ok' })).toBe('connected')
    expect(
      hubStatusFromHealth({ ...row, connected: false, status: 'disconnected' }),
    ).toBe('not-connected')
  })
})
