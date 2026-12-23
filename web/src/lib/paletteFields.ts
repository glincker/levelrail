// Single settings fields, so search can land on the control and not just the page.
export const PALETTE_FIELDS = [
  {
    id: 'password',
    to: '/settings/account',
    hash: 'account-password',
    area: 'account',
  },
  {
    id: 'passkeys',
    to: '/settings/account',
    hash: 'passkeys',
    area: 'account',
  },
  {
    id: 'two-factor',
    to: '/settings/account',
    hash: 'two-factor',
    area: 'account',
  },
  {
    id: 'sessions',
    to: '/settings/account',
    hash: 'sessions',
    area: 'account',
  },
  {
    id: 'theme',
    to: '/settings/appearance',
    hash: 'color',
    area: 'appearance',
  },
  {
    id: 'text-size',
    to: '/settings/appearance',
    hash: 'type',
    area: 'appearance',
  },
  { id: 'invite', to: '/settings/users', hash: undefined, area: 'users' },
  {
    id: 'auto-updates',
    to: '/settings/updates',
    hash: 'auto-updates',
    area: 'updates',
  },
  { id: 'volumes', to: '/settings/general', hash: 'volumes', area: 'general' },
  { id: 'secrets', to: '/settings/general', hash: 'secrets', area: 'general' },
] as const
