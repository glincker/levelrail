import type { TFunction } from 'i18next'
import type { Grant, GrantAction } from '../../../queries/cloudflareGrants'
import type { CloudflareZone } from '../../../queries/cloudflareZones'

export const EXPIRY_WARN_DAYS = 7
const DAY_MS = 86_400_000

// "cloudflare.dns.write" and "dns.write" both become "dns_write" (an i18n key).
export function flatKey(name: string): string {
  return name.replace(/^cloudflare\./, '').replace(/[^a-z0-9]+/gi, '_')
}

export type ParsedScope =
  | { kind: 'account' }
  | { kind: 'zone'; zone: string }
  | { kind: 'zoneArea'; zone: string; area: string }
  | { kind: 'accountArea'; area: string }
  | { kind: 'unknown' }

export function parseScope(scope: string): ParsedScope {
  if (scope === 'account') return { kind: 'account' }
  const acc = /^account\/area:(\w+)$/.exec(scope)
  if (acc) return { kind: 'accountArea', area: acc[1] ?? '' }
  const za = /^zone:([^/]+)\/area:(\w+)$/.exec(scope)
  if (za) return { kind: 'zoneArea', zone: za[1] ?? '', area: za[2] ?? '' }
  const z = /^zone:([^/]+)$/.exec(scope)
  if (z) return { kind: 'zone', zone: z[1] ?? '' }
  return { kind: 'unknown' }
}

export const ZONE_AREAS = ['dns', 'edge'] as const
export const ACCOUNT_AREAS = ['tunnels', 'workers', 'r2', 'access'] as const

export interface ScopeOption {
  value: string
  kind: ParsedScope['kind']
  zone?: string
  area?: string
}

// Widest first, so the safest narrow choice is the last of its group.
export function scopeOptions(zones: CloudflareZone[]): ScopeOption[] {
  const out: ScopeOption[] = [{ value: 'account', kind: 'account' }]
  for (const area of ACCOUNT_AREAS) {
    out.push({ value: `account/area:${area}`, kind: 'accountArea', area })
  }
  for (const z of zones) {
    out.push({ value: `zone:${z.id}`, kind: 'zone', zone: z.id })
    for (const area of ZONE_AREAS) {
      out.push({
        value: `zone:${z.id}/area:${area}`,
        kind: 'zoneArea',
        zone: z.id,
        area,
      })
    }
  }
  return out
}

// A narrow, low-risk starting point: DNS in the first zone, else tunnels.
export function defaultScope(zones: CloudflareZone[]): string {
  return zones[0] ? `zone:${zones[0].id}/area:dns` : 'account/area:tunnels'
}

export interface Preset {
  id: 'viewer' | 'dnsEditor' | 'tunnelOperator' | 'edgeAdmin'
  actions: string[]
  // Scope the preset belongs to, when the current one cannot hold it.
  area: 'dns' | 'tunnels' | 'edge' | null
}

export const PRESETS: readonly Preset[] = [
  { id: 'viewer', actions: ['view'], area: null },
  { id: 'dnsEditor', actions: ['view', 'dns_write'], area: 'dns' },
  { id: 'tunnelOperator', actions: ['view', 'tunnels_write'], area: 'tunnels' },
  { id: 'edgeAdmin', actions: ['view', 'edge_write'], area: 'edge' },
]

// Resolves a preset's flat keys to the action names the server offers.
export function presetActions(
  preset: Preset,
  available: GrantAction[],
): string[] {
  return available
    .filter((a) => preset.actions.includes(flatKey(a.name)))
    .map((a) => a.name)
}

// Scope that fits the preset: keep the current one when it already does.
export function scopeForPreset(
  preset: Preset,
  current: string,
  zones: CloudflareZone[],
): string {
  if (!preset.area) return current
  const p = parseScope(current)
  if ('area' in p && p.area === preset.area) return current
  if (preset.area === 'tunnels') return 'account/area:tunnels'
  const zone = ('zone' in p && p.zone) || zones[0]?.id
  return zone ? `zone:${zone}/area:${preset.area}` : current
}

export function scopeLabel(
  scope: string,
  zones: CloudflareZone[],
  t: TFunction<'cloudflareHub'>,
): string {
  const p = parseScope(scope)
  const zoneName = (id: string) => zones.find((z) => z.id === id)?.name ?? id
  switch (p.kind) {
    case 'account':
      return t('grants.scope.account')
    case 'accountArea':
      return t(`grants.scope.areaAccount.${p.area}`, { defaultValue: scope })
    case 'zone':
      return t('grants.scope.zone', { zone: zoneName(p.zone) })
    case 'zoneArea':
      return t(`grants.scope.areaZone.${p.area}`, {
        zone: zoneName(p.zone),
        defaultValue: scope,
      })
    default:
      return scope
  }
}

export type ExpiryChoice = 'keep' | 1 | 7 | 30 | 'never'
export const EXPIRY_CHOICES: readonly Exclude<ExpiryChoice, 'keep'>[] = [
  1,
  7,
  30,
  'never',
]

export function expiryToIso(
  choice: ExpiryChoice,
  now: number,
): string | null | undefined {
  if (choice === 'keep') return undefined
  if (choice === 'never') return null
  return new Date(now + choice * DAY_MS).toISOString()
}

export function daysLeft(expiresAt: string, now: number): number {
  return (new Date(expiresAt).getTime() - now) / DAY_MS
}

export function groupByTeam(
  grants: Grant[],
): { teamId: string; teamName: string; grants: Grant[] }[] {
  const map = new Map<
    string,
    { teamId: string; teamName: string; grants: Grant[] }
  >()
  for (const g of grants) {
    const row = map.get(g.team_id) ?? {
      teamId: g.team_id,
      teamName: g.team_name,
      grants: [],
    }
    row.grants.push(g)
    map.set(g.team_id, row)
  }
  return [...map.values()].sort((a, b) => a.teamName.localeCompare(b.teamName))
}

// ref: 4759081e616a
