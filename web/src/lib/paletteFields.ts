import type { Ability } from '../types/token'
import type { ExperimentalFeature } from './experimental'

export interface PaletteField {
  id: string
  to: string
  hash?: string
  search?: Record<string, string>
  area: string
  /** Hides the entry from people whose card would render nothing. */
  ability?: Ability
  /** A whole page or action, listed with pages and not under Settings. */
  page?: boolean
  feature?: ExperimentalFeature
}

const CLEANUP_DISK = {
  to: '/settings/cleanup',
  search: { tab: 'disk' },
  area: 'cleanup',
  ability: 'root',
} as const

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
  { id: 'disk-autopilot', hash: 'disk-autopilot', ...CLEANUP_DISK },
  { id: 'disk-budget', hash: 'disk-budget', ...CLEANUP_DISK },
  { id: 'docker-networks', hash: 'docker-networks', ...CLEANUP_DISK },
  {
    id: 'unused-images',
    to: '/storage',
    hash: 'unused-images',
    area: 'storage',
    ability: 'root',
  },
  {
    id: 'stale-secrets',
    to: '/settings/security',
    hash: 'stale-secrets',
    area: 'security',
    ability: 'root',
  },
  {
    id: 'secret-links',
    to: '/settings/account',
    hash: 'secret-links',
    area: 'account',
  },
  {
    id: 'top-processes',
    to: '/settings/control-plane-health',
    hash: 'top-processes',
    area: 'health',
    ability: 'root',
  },
  {
    id: 'version-catalog',
    to: '/settings/database-upgrades',
    hash: 'version-catalog',
    area: 'databases',
  },
  {
    id: 'dns-lookups',
    to: '/network',
    hash: 'dns-lookups',
    area: 'network',
  },
  {
    id: 'update-window',
    to: '/settings/updates',
    hash: 'auto-updates',
    area: 'updates',
  },
  {
    id: 'sign-in-approvals',
    to: '/settings/security',
    hash: 'sign-in-requests',
    area: 'security',
  },
  {
    id: 'recovery-readiness',
    to: '/backups',
    hash: 'readiness-title',
    area: 'backups',
    page: true,
  },
  {
    id: 'server-inventory',
    to: '/nodes/inventory',
    area: 'nodes',
    ability: 'root',
    page: true,
  },
  {
    id: 'network-register',
    to: '/nodes/addresses',
    area: 'nodes',
    ability: 'root',
    page: true,
  },
  {
    id: 'asset-records',
    to: '/nodes/assets',
    area: 'nodes',
    ability: 'root',
    page: true,
  },
  {
    id: 'restore-stack',
    to: '/settings/stacks',
    area: 'stacks',
    feature: 'iac',
    page: true,
  },
  {
    id: 'stack-from-template',
    to: '/settings/stack-templates',
    area: 'stacks',
    feature: 'iac',
    page: true,
  },
] as const satisfies readonly PaletteField[]

export function visibleFields(can: (ability: Ability) => boolean) {
  return PALETTE_FIELDS.filter((f) => !('ability' in f) || can(f.ability))
}

// Stable identity, so React calls it on mount only: cards that load late are
// missed by the router's own hash scroll.
export function scrollIfHashed(el: HTMLElement | null) {
  if (el && el.id && window.location.hash === `#${el.id}`) {
    el.scrollIntoView?.({ block: 'start' })
  }
}
