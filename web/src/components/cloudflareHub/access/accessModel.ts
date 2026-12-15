import type { TFunction } from 'i18next'
import { cn } from '@/lib/utils'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import {
  isAccessAppExists,
  isAccessNotSetUp,
  isInvalidAccessRule,
  isAccessUnmanaged,
  type AccessApp,
  type AccessIdp,
  type AccessRule,
} from '../../../queries/cloudflareAccess'

// Cloudflare accepts 15 minutes to 720 hours.
export const SESSION_MIN_MINUTES = 15
export const SESSION_MAX_MINUTES = 720 * 60
export const DEFAULT_SESSION = '24h'
export const SESSION_CHIPS = [
  { value: '1h', label: '1h' },
  { value: '8h', label: '8h' },
  { value: '24h', label: '24h' },
  { value: '168h', label: '7d' },
  { value: '720h', label: '30d' },
] as const

const SESSION_RE = /^(\d+)(m|h)$/

export function sessionMinutes(value: string): number | null {
  const m = SESSION_RE.exec(value.trim())
  if (!m) return null
  return Number(m[1]) * (m[2] === 'h' ? 60 : 1)
}

export function sessionValid(value: string): boolean {
  const n = sessionMinutes(value)
  return n !== null && n >= SESSION_MIN_MINUTES && n <= SESSION_MAX_MINUTES
}

export function sessionLabel(value: string): string {
  return SESSION_CHIPS.find((c) => c.value === value)?.label ?? value
}

export const emailValid = (v: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v)
export const emailDomainValid = (v: string) =>
  /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/.test(v)
export const hostValid = emailDomainValid

export const emptyRule = (): AccessRule => ({
  emails: [],
  email_domains: [],
  idp_ids: [],
})

export const ruleCount = (r: AccessRule) =>
  r.emails.length + r.email_domains.length + r.idp_ids.length

// The rule an editor starts from: every identity include on the allow policies.
export function appRule(app: AccessApp): AccessRule {
  const rule = emptyRule()
  for (const p of app.policies) {
    if (p.decision !== 'allow') continue
    rule.emails.push(...p.include.emails)
    rule.email_domains.push(...p.include.email_domains)
    rule.idp_ids.push(...p.include.idp_ids)
  }
  return {
    emails: [...new Set(rule.emails)],
    email_domains: [...new Set(rule.email_domains)],
    idp_ids: [...new Set(rule.idp_ids)],
  }
}

export const sameRule = (a: AccessRule, b: AccessRule) =>
  (['emails', 'email_domains', 'idp_ids'] as const).every(
    (k) => a[k].length === b[k].length && a[k].every((v) => b[k].includes(v)),
  )

export const appEveryone = (app: AccessApp) =>
  app.policies.some((p) => p.include.everyone)

export const decisions = (app: AccessApp) => [
  ...new Set(app.policies.map((p) => p.decision)),
]

export const idpName = (idps: AccessIdp[], id: string) =>
  idps.find((i) => i.id === id)?.name ?? id

export function accessErrorMessage(
  e: unknown,
  t: TFunction<'cloudflareHub'>,
): string {
  if (isInvalidAccessRule(e)) return t('access.err.invalidRule')
  if (isAccessAppExists(e)) return t('access.err.exists')
  if (isAccessNotSetUp(e)) return t('access.err.notSetUp')
  if (isAccessUnmanaged(e)) return t('access.err.unmanaged')
  return hubStepUpMessage(e, t)
}

export const accessChipClass = (on: boolean) =>
  cn(
    'inline-flex h-7 items-center rounded-glinr-pill px-3 text-xs font-medium transition-colors motion-reduce:transition-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
    on
      ? 'bg-foreground text-background'
      : 'bg-muted text-muted-foreground hover:text-foreground',
  )

// ref: a50728e1b37c
