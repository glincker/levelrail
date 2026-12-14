// Wire shapes of GET /api/v1/domains/{hostname}. The Cloudflare keys are null
// when there is no zone, cache or grant, and absent without cloudflare.view.

export type DomainSource = 'levelrail' | 'cloudflare' | 'both'
export type CheckStatus = 'ok' | 'warn' | 'fail'

export type CheckId =
  | 'cert_expired'
  | 'cert_expiring'
  | 'dns_drift'
  | 'dns_not_proxied'
  | 'tunnel_unhealthy'
  | 'no_always_https'
  | 'dns_not_resolving'
  | 'unreachable'

export interface DomainApp {
  id: string
  name: string
  url: string
  target: string
}

export interface DomainCloudflare {
  zone_id: string
  zone: string
  status: string
  plan: string
  nameservers: string[]
  proxied: boolean
  managed_by: 'cloudflare'
  favicon: boolean
}

export interface DomainDnsRecord {
  id: string
  type: string
  name: string
  content: string
  source: string
  managed_by: string
  proxied: boolean
  ttl: number
  drift: boolean
}

export interface DomainCertificate {
  issuer: string
  kind: 'origin' | 'edge'
  status: string
  not_after: string
  days_left: number
  auto_renew: boolean
}

export interface DomainTunnel {
  id: string
  name: string
  healthy: boolean
  route: string
}

export interface DomainSecurity {
  ssl: string
  always_https: boolean
  min_tls: string
  hsts: boolean
}

export interface DomainAnalytics {
  requests_24h: number
  cached_pct: number
  errors_5xx_24h: number
  sparkline: number[]
}

export interface DomainProbe {
  ok: boolean
  checked_at?: string
  latency_ms?: number
}

export interface DomainHealth {
  reachable: DomainProbe | null
  https: DomainProbe | null
  dns_resolves: DomainProbe | null
}

export interface DomainActivityRow {
  id?: string
  action?: string
  summary?: string
  actor?: string
  at?: string
  [key: string]: unknown
}

export interface DomainCheck {
  id: CheckId
  status: CheckStatus
  message: string
  fix?: { action: string; href: string }
}

export interface DomainMeta {
  cached: boolean
  stale: boolean
  age_seconds: number
  pending: boolean
}

export interface DomainDetail {
  hostname: string
  apex: string
  source: DomainSource
  app: DomainApp | null
  certificate: DomainCertificate | null
  health: DomainHealth | null
  activity: DomainActivityRow[]
  checks: DomainCheck[]
  meta: DomainMeta
  cloudflare?: DomainCloudflare | null
  dns?: { records: DomainDnsRecord[] } | null
  security?: DomainSecurity | null
  analytics?: DomainAnalytics | null
  tunnel?: DomainTunnel | null
}

// ref: f29ccfa19d75
