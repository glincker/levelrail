import { describe, expect, it } from 'vitest'
import type { UserResource } from '../../queries/users'
import { filterUsers, userExportRows } from './userFilter'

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

describe('userExportRows', () => {
  it('writes one row per user under the header', () => {
    const rows = userExportRows(
      [
        {
          id: 'u1',
          email: 'a@example.com',
          display_name: 'Ana',
          has_password: true,
          providers: ['github'],
          abilities: ['read', 'deploy'],
          role: 'operator',
          is_first_user: false,
          created_at: '2026-12-01T00:00:00Z',
          disabled: true,
          must_change_password: false,
        },
      ],
      ['h'],
      { yes: 'Yes', no: 'No' },
    )
    expect(rows).toEqual([
      ['h'],
      [
        'a@example.com',
        'Ana',
        'operator',
        'read deploy',
        'github password',
        '',
        'Yes',
        'No',
      ],
    ])
  })
})
