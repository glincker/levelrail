import type { CertificateCenterRow } from './certificateCenter'
import { isInternalCert, isProxyManagedCert } from './certStatus'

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

export type CertBadgeId =
  | 'public'
  | 'staging'
  | 'internal'
  | 'own'
  | 'proxy'
  | 'wildcard'
  | 'expired'
  | 'expiring'
  | 'stalled'
  | 'failed'
  | 'revoked'
  | 'unused'
  | 'pending'

export type CertBadgeTone = 'danger' | 'warning' | 'info' | 'muted' | 'success'

export interface CertBadge {
  id: CertBadgeId
  tone: CertBadgeTone
}

const TONE: Record<CertBadgeId, CertBadgeTone> = {
  expired: 'danger',
  failed: 'danger',
  revoked: 'danger',
  stalled: 'danger',
  expiring: 'warning',
  staging: 'warning',
  pending: 'muted',
  unused: 'muted',
  internal: 'muted',
  public: 'success',
  own: 'info',
  proxy: 'info',
  wildcard: 'info',
}

function names(row: CertificateCenterRow): string[] {
  return [row.domain, ...(row.cert?.sans ?? [])]
}

export function isWildcardRow(row: CertificateCenterRow): boolean {
  return names(row).some((n) => n.startsWith('*.'))
}

// Only facts the API reports: kind and source come from the server, never an issuer guess.
export function certBadgesFor(row: CertificateCenterRow): CertBadge[] {
  const { cert } = row
  const ids: CertBadgeId[] = []
  if (!cert) {
    ids.push(row.tlsOwner === 'proxy' ? 'proxy' : 'pending')
  } else {
    const internal = isInternalCert(cert) || cert.kind === 'internal'
    if (cert.status === 'expired') ids.push('expired')
    else if (cert.status === 'expiring_soon' && !internal) ids.push('expiring')
    if (cert.acme_failure) ids.push('failed')
    else if (cert.renewal === 'stalled') ids.push('stalled')
    if (cert.ocsp_status === 'revoked') ids.push('revoked')
    if (isProxyManagedCert(cert)) ids.push('proxy')
    else if (cert.source === 'custom' || cert.kind === 'custom') ids.push('own')
    else if (cert.kind === 'staging') ids.push('staging')
    else if (internal) ids.push('internal')
    else if (cert.kind === 'letsencrypt') ids.push('public')
  }
  if (isWildcardRow(row)) ids.push('wildcard')
  if (!row.appName) ids.push('unused')
  return ids.map((id) => ({ id, tone: TONE[id] }))
}

export function isAtRisk(row: CertificateCenterRow): boolean {
  return certBadgesFor(row).some(
    (b) => b.tone === 'danger' || b.id === 'expiring',
  )
}

export function matchesFilter(
  row: CertificateCenterRow,
  filter: CertHubFilter,
): boolean {
  const ids = certBadgesFor(row).map((b) => b.id)
  switch (filter) {
    case 'all':
      return true
    case 'risk':
      return isAtRisk(row)
    case 'public':
      return ids.includes('public') || ids.includes('staging')
    case 'internal':
      return ids.includes('internal')
    case 'own':
      return ids.includes('own')
    case 'wildcard':
      return ids.includes('wildcard')
  }
}

export function matchesQuery(
  row: CertificateCenterRow,
  query: string,
): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  const hay = [...names(row), row.appName ?? '', row.cert?.issuer ?? '']
  return hay.some((s) => s.toLowerCase().includes(q))
}

// Issuer CommonName patterns per CA. R/E plus digits and WR/WE plus digits are the
// published intermediate names of Let's Encrypt and Google Trust Services.
const ISSUER_BRANDS: readonly (readonly [RegExp, string])[] = [
  [/let'?s\s?encrypt|^\(staging\)/i, 'letsencrypt'],
  [/^(R|E)\d{1,2}$/, 'letsencrypt'],
  [/google trust|^gts\b|^w[re]\d$/i, 'google'],
  [/cloudflare.*origin/i, 'cloudflareoriginca'],
  [/cloudflare/i, 'cloudflare'],
  [/zerossl/i, 'zerossl'],
  [/digicert/i, 'digicert'],
  [/sectigo/i, 'sectigo'],
  [/comodo/i, 'comodo'],
  [/globalsign/i, 'globalsign'],
  [/buypass/i, 'buypass'],
  [/ssl\.com/i, 'sslcom'],
  [/go\s?daddy/i, 'godaddy'],
  [/amazon/i, 'amazon'],
]

/** issuerBrandSlug maps a certificate's issuer to a brand slug, or null when unknown. */
export function issuerBrandSlug(
  issuer: string | undefined,
  kind?: string,
): string | null {
  if (kind === 'letsencrypt' || kind === 'staging') return 'letsencrypt'
  if (kind === 'internal') return 'internal'
  const value = (issuer ?? '').trim()
  if (!value) return null
  for (const [re, slug] of ISSUER_BRANDS) if (re.test(value)) return slug
  if (/local authority|internal/i.test(value)) return 'internal'
  return null
}

// Quote anything a shell would expand or split, wildcards included.
export function shellArg(v: string): string {
  return /^[\w.:@/=-]+$/.test(v) ? v : `'${v.replace(/'/g, `'\\''`)}'`
}

export interface CliHintCommand {
  id: string
  command: string
}

export function certHubCommands(
  cli: string,
  view: CertHubView,
  focus?: { app: string; domain: string },
): CliHintCommand[] {
  const c = (id: string, args: string): CliHintCommand => ({
    id,
    command: `${cli} ${args}`,
  })
  switch (view) {
    case 'domains': {
      const list = [c('domainsList', 'domains list'), c('ctList', 'certs ct')]
      if (focus) {
        const target = `${shellArg(focus.app)} ${shellArg(focus.domain)}`
        list.push(c('renew', `domains tls-cert renew ${target} --wait`))
        list.push(c('fixHttps', `domains fix-https ${shellArg(focus.domain)}`))
      }
      return list
    }
    case 'library':
      return [
        c('libraryList', 'certs library list'),
        c('libraryCoverage', 'certs library coverage'),
        c(
          'libraryValidate',
          'certs library validate --cert-file fullchain.pem --key-file privkey.pem',
        ),
        c(
          'libraryAdd',
          'certs library add --name wildcard --cert-file fullchain.pem --key-file privkey.pem --dry-run',
        ),
        c(
          'libraryReplace',
          'certs library replace ID --cert-file fullchain.pem --key-file privkey.pem --dry-run',
        ),
        c('libraryRollback', 'certs library rollback ID --version 1 --dry-run'),
        c(
          'requestCreate',
          'certs library request create --san app.example.com --key ecdsa-p256',
        ),
        c(
          'requestComplete',
          'certs library request complete ID --cert-file signed.pem',
        ),
      ]
    case 'trust':
      return [
        c('trustList', 'certs trust list'),
        c('trustAdd', 'certs trust add --file ca.pem --dry-run'),
        c('trustBundle', 'certs trust bundle --out ca-bundle.pem'),
      ]
    case 'settings':
      return [c('budget', 'certs budget'), c('ctRun', 'certs ct --run')]
  }
}

export function certDetailCommands(
  cli: string,
  app: string,
  domain: string,
  source: 'acme' | 'custom' | 'proxy' | undefined,
  library = false,
): CliHintCommand[] {
  const target = `${shellArg(app)} ${shellArg(domain)}`
  const list: CliHintCommand[] = [
    { id: 'tlsGet', command: `${cli} domains tls-cert get ${target}` },
  ]
  // A library host changes by uploading a new library version, not per domain.
  if (library) {
    list.push({
      id: 'libraryCoverage',
      command: `${cli} certs library coverage`,
    })
    return list
  }
  if (source === 'custom') {
    list.push({
      id: 'tlsClear',
      command: `${cli} domains tls-cert clear ${target}`,
    })
  } else if (source !== 'proxy') {
    list.push({
      id: 'renew',
      command: `${cli} domains tls-cert renew ${target} --wait`,
    })
  }
  if (source !== 'proxy') {
    list.push({
      id: 'tlsSet',
      command: `${cli} domains tls-cert set ${target} --cert-file fullchain.pem --key-file privkey.pem`,
    })
  }
  return list
}

// ref: e3177d978130

export function fixHttpsCommand(cli: string, domain: string): string {
  return `${cli} domains fix-https ${shellArg(domain)}`
}

export function internalCaCommands(cli: string): CliHintCommand[] {
  return [
    {
      id: 'internalCaGet',
      command: `${cli} certs internal-ca get --out ${INTERNAL_CA_FILE}`,
    },
    { id: 'internalCaTrust', command: `${cli} certs internal-ca trust` },
  ]
}

export const INTERNAL_CA_FILE = 'root.pem'

// Same commands as `certs internal-ca trust` prints; keep the two in step.
export const INTERNAL_CA_TRUST_STEPS = [
  {
    os: 'macos',
    commands: [
      `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ${INTERNAL_CA_FILE}`,
    ],
  },
  {
    os: 'debian',
    commands: [
      `sudo cp ${INTERNAL_CA_FILE} /usr/local/share/ca-certificates/levelrail-internal.crt`,
      'sudo update-ca-certificates',
    ],
  },
  {
    os: 'fedora',
    commands: [
      `sudo cp ${INTERNAL_CA_FILE} /etc/pki/ca-trust/source/anchors/levelrail-internal.crt`,
      'sudo update-ca-trust',
    ],
  },
  {
    os: 'windows',
    commands: [`certutil -addstore -f ROOT "${INTERNAL_CA_FILE}"`],
  },
] as const

export function servedCommands(cli: string): CliHintCommand[] {
  return [
    { id: 'served', command: `${cli} certs served` },
    { id: 'servedRun', command: `${cli} certs served --run` },
  ]
}

export function renewHookCommands(cli: string): CliHintCommand[] {
  return [
    { id: 'hooks', command: `${cli} certs hooks` },
    {
      id: 'hooksTest',
      command: `${cli} certs hooks test --host app.example.com`,
    },
  ]
}
