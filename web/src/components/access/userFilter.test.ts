import { describe, expect, it } from 'vitest'
import type { UserResource } from '../../queries/users'
import { filterUsers } from './userFilter'

const users = [
  { id: '1', email: 'ada@example.com', role: 'admin', last_login_at: 'x' },
  { id: '2', email: 'bo@example.com', display_name: 'Bo Lee' },
] as UserResource[]

describe('filterUsers', () => {
  it('matches name or email and narrows by state', () => {
    expect(filterUsers(users, 'lee', 'all').map((u) => u.id)).toEqual(['2'])
    expect(filterUsers(users, '', 'admin').map((u) => u.id)).toEqual(['1'])
    expect(filterUsers(users, 'ada', 'never')).toEqual([])
  })
})
