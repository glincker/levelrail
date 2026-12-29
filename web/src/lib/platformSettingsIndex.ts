// Single typed index of every platform setting. The overview search, the
// command palette and the card anchors all read from here so they cannot drift.
import { DASHBOARD_URL_ANCHOR } from '../queries/dashboardUrl'
import { registryPath } from './navRegistry'
import type platformEn from '../locales/en/platformSettings.json'

export type PlatformSettingId = keyof (typeof platformEn)['index']

export type PlatformPageId = 'https' | 'ingress' | 'addresses' | 'dns-providers'

export const PLATFORM_OVERVIEW_PATH = registryPath(
  'settings-platform',
) as '/settings/platform'

export const PLATFORM_PAGE_PATH = {
  https: `${PLATFORM_OVERVIEW_PATH}/https`,
  ingress: `${PLATFORM_OVERVIEW_PATH}/ingress`,
  addresses: `${PLATFORM_OVERVIEW_PATH}/addresses`,
  'dns-providers': `${PLATFORM_OVERVIEW_PATH}/dns-providers`,
} as const satisfies Record<PlatformPageId, string>

/** Tab order: overview first, then the four pages. */
export const PLATFORM_TAB_PATHS = [
  PLATFORM_OVERVIEW_PATH,
  PLATFORM_PAGE_PATH.https,
  PLATFORM_PAGE_PATH.ingress,
  PLATFORM_PAGE_PATH.addresses,
  PLATFORM_PAGE_PATH['dns-providers'],
] as const

export type PlatformTabTo = (typeof PLATFORM_TAB_PATHS)[number]

export interface PlatformSettingEntry {
  id: PlatformSettingId
  page: PlatformPageId
  /** Element id of the card section on that page. */
  anchor: string
  /** Extra match words, ranked with the translated title and description. */
  keywords: string
}

export const PLATFORM_ANCHORS = {
  enableHttps: 'enable-https',
  certificates: 'certificates',
  ingressSettings: 'ingress-settings',
  ingressEdge: 'ingress-edge',
  ingressDomain: 'ingress-domain',
  ingressCerts: 'ingress-certs',
  ingressVisitors: 'ingress-visitors',
  ingressHeaders: 'ingress-headers',
  ddns: 'dynamic-dns',
  dns01: 'dns01-all-hosts',
  connectivity: 'connectivity',
  reverseProxy: 'reverse-proxy-guide',
  dashboardUrl: DASHBOARD_URL_ANCHOR,
  appsBaseDomain: 'apps-base-domain',
  fallbackDomains: 'fallback-domains',
  domainAutomation: 'domain-automation',
  cloudflareDns: 'cloudflare',
  route53Dns: 'route53',
  googleCloudDns: 'google-cloud-dns',
} as const

export const PLATFORM_SETTINGS: readonly PlatformSettingEntry[] = [
  {
    id: 'enableHttps',
    page: 'https',
    anchor: PLATFORM_ANCHORS.enableHttps,
    keywords: 'https ssl tls lets encrypt acme secure padlock certificate',
  },
  {
    id: 'certificates',
    page: 'https',
    anchor: PLATFORM_ANCHORS.certificates,
    keywords: 'certificate expiry renew tls ssl issuer',
  },
  {
    id: 'ingressSettings',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ingressSettings,
    keywords: 'ingress primary domain acme email hsts proxy',
  },
  {
    id: 'dns01',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.dns01,
    keywords:
      'dns challenge dns-01 every host cgnat port 80 closed wildcard acme provider',
  },
  {
    id: 'ddns',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ddns,
    keywords: 'dynamic dns ddns duckdns public ip changes update record home',
  },
  {
    id: 'ingressEdge',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ingressEdge,
    keywords: 'edge ingress listener ports 80 443 proxy',
  },
  {
    id: 'ingressDomain',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ingressDomain,
    keywords: 'primary domain dns address',
  },
  {
    id: 'ingressCerts',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ingressCerts,
    keywords: 'acme lets encrypt email staging dns-01 fallback certificate',
  },
  {
    id: 'ingressVisitors',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ingressVisitors,
    keywords: 'cloudflare proxy upstream port',
  },
  {
    id: 'ingressHeaders',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.ingressHeaders,
    keywords: 'hsts security headers',
  },
  {
    id: 'connectivity',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.connectivity,
    keywords: 'connectivity ports reachable firewall check 80 443',
  },
  {
    id: 'reverseProxy',
    page: 'ingress',
    anchor: PLATFORM_ANCHORS.reverseProxy,
    keywords: 'reverse proxy nginx caddy traefik behind guide',
  },
  {
    id: 'dashboardUrl',
    page: 'addresses',
    anchor: PLATFORM_ANCHORS.dashboardUrl,
    keywords:
      'dashboard address url domain host public link control panel plane console hostname https ssl tls certificate set up',
  },
  {
    id: 'appsBaseDomain',
    page: 'addresses',
    anchor: PLATFORM_ANCHORS.appsBaseDomain,
    keywords: 'apps base domain wildcard subdomain default',
  },
  {
    id: 'fallbackDomains',
    page: 'addresses',
    anchor: PLATFORM_ANCHORS.fallbackDomains,
    keywords: 'fallback sslip nip domains automatic hostname ip',
  },
  {
    id: 'domainAutomation',
    page: 'addresses',
    anchor: PLATFORM_ANCHORS.domainAutomation,
    keywords: 'automation dns records auto create domains wildcard',
  },
  {
    id: 'cloudflareDns',
    page: 'dns-providers',
    anchor: PLATFORM_ANCHORS.cloudflareDns,
    keywords: 'cloudflare dns provider token zone',
  },
  {
    id: 'route53Dns',
    page: 'dns-providers',
    anchor: PLATFORM_ANCHORS.route53Dns,
    keywords: 'route 53 route53 aws amazon dns provider hosted zone',
  },
  {
    id: 'googleCloudDns',
    page: 'dns-providers',
    anchor: PLATFORM_ANCHORS.googleCloudDns,
    keywords: 'google cloud gcp dns provider service account',
  },
]

export interface PlatformSearchText {
  title: string
  description: string
}

/** Entries whose text or keywords contain every typed word. */
export function filterPlatformSettings(
  query: string,
  text: (id: PlatformSettingId) => PlatformSearchText,
): PlatformSettingEntry[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return [...PLATFORM_SETTINGS]
  return PLATFORM_SETTINGS.filter((entry) => {
    const t = text(entry.id)
    const hay =
      `${t.title} ${t.description} ${entry.keywords} ${entry.page}`.toLowerCase()
    return words.every((w) => hay.includes(w))
  })
}
