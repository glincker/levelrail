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

// Exports exactly what the filter shows, for access reviews.
export function userExportRows(
  users: UserResource[],
  header: string[],
  words: { yes: string; no: string },
): string[][] {
  const flag = (v: boolean) => (v ? words.yes : words.no)
  return [
    header,
    ...users.map((u) => [
      u.email,
      u.display_name ?? '',
      u.role ?? '',
      u.abilities.join(' '),
      [...u.providers, ...(u.has_password ? ['password'] : [])].join(' '),
      u.last_login_at ?? '',
      flag(u.disabled),
      flag(u.must_change_password),
    ]),
  ]
}

// Header order matches userExportRows.
export const USER_EXPORT_COLUMNS = [
  'email',
  'name',
  'role',
  'abilities',
  'methods',
  'lastSignIn',
  'disabled',
  'passwordChange',
] as const

// ref: e825e460f882
