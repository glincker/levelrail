// URL params only: the route validates these at boot, before the page chunk loads.
export type CertHubView = 'domains' | 'library' | 'trust' | 'settings'
export const CERT_HUB_VIEWS: readonly CertHubView[] = [
  'domains',
  'library',
  'trust',
  'settings',
]

export function isCertHubView(v: unknown): v is CertHubView {
  return (
    typeof v === 'string' && (CERT_HUB_VIEWS as readonly string[]).includes(v)
  )
}

export type CertHubFilter =
  'all' | 'risk' | 'public' | 'internal' | 'own' | 'wildcard'
export const CERT_HUB_FILTERS: readonly CertHubFilter[] = [
  'all',
  'risk',
  'public',
  'internal',
  'own',
  'wildcard',
]

export function isCertHubFilter(v: unknown): v is CertHubFilter {
  return (
    typeof v === 'string' && (CERT_HUB_FILTERS as readonly string[]).includes(v)
  )
}

export type CertHealth = 'expired' | 'expiring' | 'healthy'
export type HealthFilter = CertHealth | 'unused'

export function isHealthFilter(v: unknown): v is HealthFilter {
  return (
    v === 'expired' || v === 'expiring' || v === 'healthy' || v === 'unused'
  )
}

// ref: e4f2318c216d
