import type { TFunction } from 'i18next'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import {
  HSTS_AGES,
  type SecurityPatch,
  type ZoneSecurity,
} from '../../../queries/cloudflareSecurity'

type Translate = TFunction<'cloudflareHub'>

export type SecurityDraft = SecurityPatch

export const effective = (
  data: ZoneSecurity,
  draft: SecurityDraft,
): Required<Omit<SecurityPatch, 'force'>> => ({
  ssl: draft.ssl ?? data.ssl,
  always_https: draft.always_https ?? data.always_https,
  hsts: draft.hsts ?? data.hsts,
  min_tls: draft.min_tls ?? data.min_tls,
})

const sameHsts = (a: ZoneSecurity['hsts'], b: ZoneSecurity['hsts']) =>
  a.enabled === b.enabled &&
  a.max_age === b.max_age &&
  a.include_subdomains === b.include_subdomains &&
  a.preload === b.preload

// Only fields that differ from the live value go on the wire.
export function buildPatch(
  data: ZoneSecurity,
  draft: SecurityDraft,
): SecurityPatch {
  const patch: SecurityPatch = {}
  if (draft.ssl !== undefined && draft.ssl !== data.ssl) patch.ssl = draft.ssl
  if (
    draft.always_https !== undefined &&
    draft.always_https !== data.always_https
  )
    patch.always_https = draft.always_https
  if (draft.min_tls !== undefined && draft.min_tls !== data.min_tls)
    patch.min_tls = draft.min_tls
  if (draft.hsts !== undefined && !sameHsts(draft.hsts, data.hsts))
    patch.hsts = draft.hsts
  return patch
}

export const isPatchEmpty = (p: SecurityPatch) => Object.keys(p).length === 0

// The first segment of a diff field names the setting, whatever the nesting.
export const fieldHead = (field: string) => field.split(/[.[]/)[0] ?? field

export function ageLabel(seconds: number, t: Translate): string {
  const hit = HSTS_AGES.find((a) => a.seconds === seconds)
  return hit
    ? t(`security.age.${hit.id}`)
    : t('security.ageSeconds', { value: seconds })
}

export function formatValue(field: string, v: unknown, t: Translate): string {
  if (typeof v === 'boolean') return t(v ? 'security.on' : 'security.off')
  if (typeof v === 'number' && field.includes('max_age')) return ageLabel(v, t)
  if (typeof v === 'object' && v !== null) {
    const h = v as Partial<ZoneSecurity['hsts']>
    if (h.enabled === false) return t('security.off')
    return typeof h.max_age === 'number' ? ageLabel(h.max_age, t) : ''
  }
  return typeof v === 'string' ? v : ''
}

export function securityErrorMessage(e: unknown, t: Translate): string {
  return hubStepUpMessage(e, t)
}

// ref: fbe00ca5c1c0
