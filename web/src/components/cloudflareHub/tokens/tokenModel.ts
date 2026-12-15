import type { TFunction } from 'i18next'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import { hasCode } from '../../../queries/cloudflareApi'
import type { CloudflarePermission } from '../../../queries/cloudflareHub'
import { isHubTokenInUse } from '../../../queries/cloudflareTokens'

export const TTL_CHOICES = [30, 90, 365] as const
export const DEFAULT_TTL = 90
export const NO_TTL = 0

export interface TokenPreset {
  feature: string
  groups: string[]
}

// Presets come from the hub's own recommended permissions, grouped by the feature they unlock.
export function tokenPresets(perms: CloudflarePermission[]): TokenPreset[] {
  const byFeature = new Map<string, string[]>()
  for (const p of perms) {
    for (const f of p.features) {
      byFeature.set(f, [...(byFeature.get(f) ?? []), p.name])
    }
  }
  return [...byFeature].map(([feature, groups]) => ({ feature, groups }))
}

export type ResourceKind = 'zone' | 'account'

export const zoneResource = (id: string) => `zone/${id}`
export const ACCOUNT_RESOURCE = 'account'

export function toggle(list: string[], value: string): string[] {
  return list.includes(value)
    ? list.filter((v) => v !== value)
    : [...list, value]
}

export function defaultTokenName(host: string): string {
  const slug = host.replace(/[^a-z0-9]+/gi, '-').replace(/^-|-$/g, '')
  return slug ? `levelrail-${slug}` : 'levelrail-token'
}

export function tokenErrorMessage(
  e: unknown,
  t: TFunction<'cloudflareHub'>,
): string {
  if (isHubTokenInUse(e)) return t('tokens.err.hubInUse')
  if (hasCode(e, 'invalid_token_request')) return t('tokens.err.invalid')
  if (hasCode(e, 'invalid_resource')) return t('tokens.err.invalidResource')
  return hubStepUpMessage(e, t)
}

// ref: 04b04a61a92e
