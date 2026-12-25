import type { UsageMode } from '../../lib/usage/modes'

export const READY_GROUPS = ['web', 'home', 'developer'] as const
export type ReadyGroup = (typeof READY_GROUPS)[number]

/** Catalog ids with the product's own name, which is the same in every language. */
export const READY_APPS: Record<
  ReadyGroup,
  readonly { id: string; name: string }[]
> = {
  web: [
    { id: 'wordpress', name: 'WordPress' },
    { id: 'ghost', name: 'Ghost' },
    { id: 'umami', name: 'Umami' },
  ],
  home: [
    { id: 'jellyfin', name: 'Jellyfin' },
    { id: 'immich', name: 'Immich' },
    { id: 'vaultwarden', name: 'Vaultwarden' },
  ],
  developer: [
    { id: 'n8n', name: 'n8n' },
    { id: 'gitea', name: 'Gitea' },
    { id: 'uptime-kuma', name: 'Uptime Kuma' },
  ],
}

/** The group shown first follows how the server is used. */
export function groupForMode(mode: UsageMode | null | undefined): ReadyGroup {
  if (mode === 'home') return 'home'
  if (mode === 'computer') return 'developer'
  return 'web'
}

/** mainService is the part of a template people open: the one named like the app, else one with an address. */
export function mainService<
  T extends { name: string; domains?: string[] | null },
>(id: string, services: readonly T[]): T | undefined {
  return (
    services.find((s) => s.name === id) ??
    services.find((s) => (s.domains ?? []).length > 0) ??
    services[0]
  )
}

// ref: ac4eb939c620
