import { describe, expect, it } from 'vitest'
import { normalizeActivityItem } from './cloudflareActivity'

const base = {
  id: 'a1',
  at: '2026-12-14T10:00:00Z',
  action: 'dns.update',
  target: 'example.com',
}

describe('normalizeActivityItem', () => {
  it('reads the contract shape (by, result)', () => {
    const item = normalizeActivityItem({ ...base, by: 'ana', result: 'failed' })
    expect(item.actor.name).toBe('ana')
    expect(item.status).toBe('failed')
  })

  it('reads the shipped shape (actor.name, status)', () => {
    const item = normalizeActivityItem({
      ...base,
      actor: { name: 'bo', kind: 'user' },
      status: 'partial',
    })
    expect(item.actor).toEqual({ name: 'bo', kind: 'user' })
    expect(item.status).toBe('partial')
  })
})
