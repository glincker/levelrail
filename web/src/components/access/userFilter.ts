import type { UserResource } from '../../queries/users'

export const USER_STATES = [
  'all',
  'admin',
  'disabled',
  'passwordChange',
  'never',
] as const

export type UserState = (typeof USER_STATES)[number]

const MATCHES: Record<UserState, (u: UserResource) => boolean> = {
  all: () => true,
  admin: (u) => u.role === 'admin',
  disabled: (u) => u.disabled === true,
  passwordChange: (u) => u.must_change_password === true,
  never: (u) => !u.last_login_at,
}

export function filterUsers(
  users: UserResource[],
  query: string,
  state: UserState,
): UserResource[] {
  const q = query.trim().toLowerCase()
  return users.filter(
    (u) =>
      MATCHES[state](u) &&
      (q === '' ||
        u.email.toLowerCase().includes(q) ||
        (u.display_name ?? '').toLowerCase().includes(q)),
  )
}

export function countUsers(users: UserResource[], state: UserState): number {
  return users.filter(MATCHES[state]).length
}

// ref: e825e460f882
