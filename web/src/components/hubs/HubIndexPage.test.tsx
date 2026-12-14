import { describe, expect, it } from 'vitest'
import { HUBS } from '@/lib/hubRegistry'

describe('hub registry', () => {
  it('lists Cloudflare with a unique id and route under /hubs', () => {
    expect(HUBS.map((h) => h.id)).toEqual(['cloudflare'])
    for (const hub of HUBS) expect(hub.to).toBe(`/hubs/${hub.id}`)
  })
})
