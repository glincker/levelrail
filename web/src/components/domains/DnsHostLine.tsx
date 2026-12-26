import { useTranslation } from 'react-i18next'
import type { DomainCheckResult } from '../../queries/domainCheck'

const HOST_NAMES: Record<string, string> = {
  cloudflare: 'Cloudflare',
  route53: 'Amazon Route 53',
  digitalocean: 'DigitalOcean',
  hetzner: 'Hetzner',
  namecheap: 'Namecheap',
  godaddy: 'GoDaddy',
  porkbun: 'Porkbun',
  google: 'Google',
  azure: 'Azure DNS',
  ns1: 'NS1',
  desec: 'deSEC',
}

// Only these have a DNS API the server can write records with.
const CONNECTABLE = new Set(['cloudflare', 'route53', 'google'])

/** DnsHostLine says where the zone is hosted, so the user knows where to add the record. */
export function DnsHostLine({ check }: { check: DomainCheckResult }) {
  const { t } = useTranslation('domainAttach')
  const host = check.nameserver_provider ?? ''
  const name = HOST_NAMES[host]
  if (!name) return null
  return (
    <p className="text-sm text-muted-foreground">
      {t('dnsHost.at', { zone: check.zone ?? check.domain, provider: name })}{' '}
      {CONNECTABLE.has(host) && check.dns_provider === 'none' ? (
        <a
          href="/settings/platform/dns-providers"
          className="underline underline-offset-4"
        >
          {t('dnsHost.connect')}
        </a>
      ) : null}
    </p>
  )
}

// ref: 45d4dd146aab
