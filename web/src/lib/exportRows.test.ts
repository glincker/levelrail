import { describe, expect, it } from 'vitest'
import type { ServedToken } from '@/types/tokenList'
import { tokenRows } from './exportRows'

describe('tokenRows', () => {
  it('never writes anything but the four listed columns', () => {
    const token = {
      id: 'tok_1',
      name: 'ci',
      abilities: ['read', 'deploy'],
      token: 'secret-value',
      status: 'active',
      created_at: '2026-01-01T00:00:00Z',
    } as unknown as ServedToken
    const rows = tokenRows([token])
    expect(rows[1]).toEqual(['ci', 'read deploy', '', ''])
    expect(rows.flat()).not.toContain('secret-value')
  })
})
