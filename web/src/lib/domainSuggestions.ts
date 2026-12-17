import type { DnsPropagationAnswer } from '../types/dns'

export const DOMAIN_PATTERN =
  /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$/i

const IPV4 = /^(\d{1,3})(\.\d{1,3}){3}$/

export function isIPv4(value: string): boolean {
  return IPV4.test(value)
}

export function isIPAddress(value: string): boolean {
  return isIPv4(value) || value.includes(':')
}

export function isDomainName(value: string): boolean {
  return DOMAIN_PATTERN.test(value) && !isIPv4(value)
}

/** Why a candidate is offered; each maps to a short i18n reason. */
export type DomainSuggestionReason =
  | 'visiting'
  | 'serverHost'
  | 'automatic'
  | 'zone'
  | 'appsBase'
  | 'previewZone'
  | 'routed'

export interface DomainSuggestion {
  /** The full domain, or the suffix (".example.com") for a zone row. */
  value: string
  reason: DomainSuggestionReason
  /** True when value is a suffix the user completes with a name. */
  suffix: boolean
  provider?: string
}

export interface DomainSuggestionSources {
  current: string
  visitingHost?: string
  publicHost?: string
  fallbackDomainsEnabled?: boolean
  appsBaseDomain?: string
  zones?: ReadonlyArray<{ name: string; provider: string }>
  previewZone?: string
  routedDomains?: readonly string[]
}

function parentOf(domain: string): string | undefined {
  const dot = domain.indexOf('.')
  if (dot < 0) return undefined
  const parent = domain.slice(dot + 1)
  return parent.includes('.') ? parent : undefined
}

// Only names the server already knows about: nothing here is made up.
export function buildDomainSuggestions(
  src: DomainSuggestionSources,
): DomainSuggestion[] {
  const out: DomainSuggestion[] = []
  const seen = new Set<string>([src.current.toLowerCase()])
  const add = (s: DomainSuggestion) => {
    const key = s.value.toLowerCase()
    if (seen.has(key)) return
    seen.add(key)
    out.push(s)
  }
  const visiting = src.visitingHost?.toLowerCase()
  if (visiting && visiting !== 'localhost' && isDomainName(visiting)) {
    add({ value: visiting, reason: 'visiting', suffix: false })
  }
  const host = src.publicHost?.toLowerCase()
  if (host && isDomainName(host)) {
    add({ value: host, reason: 'serverHost', suffix: false })
  }
  if (host && src.fallbackDomainsEnabled && isIPv4(host)) {
    add({
      value: `${host.replaceAll('.', '-')}.sslip.io`,
      reason: 'automatic',
      suffix: false,
    })
  }
  for (const z of src.zones ?? []) {
    add({
      value: `.${z.name}`,
      reason: 'zone',
      suffix: true,
      provider: z.provider,
    })
  }
  if (src.appsBaseDomain) {
    add({ value: `.${src.appsBaseDomain}`, reason: 'appsBase', suffix: true })
  }
  if (src.previewZone) {
    add({ value: `.${src.previewZone}`, reason: 'previewZone', suffix: true })
  }
  for (const d of src.routedDomains ?? []) {
    const parent = parentOf(d.toLowerCase())
    if (parent) add({ value: `.${parent}`, reason: 'routed', suffix: true })
  }
  return out
}

/**
 * Narrows suggestions to what the user typed. A bare name ("dash") is
 * completed against every suffix; anything with a dot filters by text.
 */
export function matchDomainSuggestions(
  all: readonly DomainSuggestion[],
  typed: string,
): DomainSuggestion[] {
  const q = typed.trim().toLowerCase()
  if (!q) return [...all]
  if (!q.includes('.')) {
    return all.flatMap((s) =>
      s.suffix
        ? [{ ...s, value: `${q}${s.value}`, suffix: false }]
        : s.value.includes(q)
          ? [s]
          : [],
    )
  }
  return all.filter((s) => s.value.includes(q) && s.value !== q)
}

export type ResolveVerdict = 'here' | 'elsewhere' | 'missing' | 'unknown'

export interface ResolveResult {
  verdict: ResolveVerdict
  values: string[]
}

/** Compares what public resolvers answer with the addresses of this server. */
export function resolveVerdict(
  answers: readonly DnsPropagationAnswer[] | undefined,
  expected: readonly string[],
): ResolveResult {
  const values = [
    ...new Set(
      (answers ?? [])
        .filter((a) => a.source === 'resolver')
        .flatMap((a) => a.values ?? []),
    ),
  ]
  if (values.length === 0) return { verdict: 'missing', values }
  if (expected.length === 0) return { verdict: 'unknown', values }
  return {
    verdict: values.some((v) => expected.includes(v)) ? 'here' : 'elsewhere',
    values,
  }
}

export interface DnsRecordHint {
  type: 'A' | 'AAAA' | 'CNAME'
  name: string
  value: string
}

/** The one record that would point a name at this server, if known. */
export function recordFor(
  name: string,
  expected: readonly string[],
  publicHost?: string,
): DnsRecordHint | undefined {
  const v4 = expected.find(isIPv4)
  if (v4) return { type: 'A', name, value: v4 }
  const v6 = expected.find((v) => v.includes(':'))
  if (v6) return { type: 'AAAA', name, value: v6 }
  if (publicHost && isDomainName(publicHost) && publicHost !== name) {
    return { type: 'CNAME', name, value: publicHost }
  }
  return undefined
}

// ref: 6cdf01a9f0d6
