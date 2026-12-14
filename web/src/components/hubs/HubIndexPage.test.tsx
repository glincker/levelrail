import { describe, expect, it } from 'vitest'
import { HUBS } from '@/lib/hubRegistry'
import { findHub, type HubsResponse } from '@/queries/hubs'
import { hubStatusFromHealth } from '@/lib/hubRegistry'

describe('hub registry', () => {
  it('lists Cloudflare with a unique id and route under /hubs', () => {
    expect(HUBS.map((h) => h.id)).toEqual(['cloudflare'])
    for (const hub of HUBS) expect(hub.to).toBe(`/hubs/${hub.id}`)
  })

  it('maps API rows to status, and a missing row or 404 to no match', () => {
    const data: HubsResponse = {
      hubs: [{ id: 'cloudflare', connected: false, status: 'disconnected' }],
    }
    const row = findHub(data, 'cloudflare')
    expect(row && hubStatusFromHealth(row)).toBe('not-connected')
    expect(findHub(null, 'cloudflare')).toBeUndefined()
    expect(
      hubStatusFromHealth({ id: 'x', connected: true, status: 'ok' }),
    ).toBe('connected')
  })
})
