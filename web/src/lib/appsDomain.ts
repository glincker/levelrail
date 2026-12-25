import { isValidDomain } from './domainWizard'
import { isLanHost } from './urlReachability'

// Names these services make from an address belong to nobody, so no app domain fits under them.
export const ADDRESS_NAMES = /(^|\.)(sslip\.io|nip\.io)$/i

/** The bare domain inside whatever was typed or pasted (a URL, a wildcard, upper case), or null. */
export function appsDomainFrom(input: string): string | null {
  const host = input
    .trim()
    .toLowerCase()
    .replace(/^[a-z][a-z0-9+.-]*:\/\//, '')
    .replace(/[/?#].*$/, '')
    .replace(/:\d+$/, '')
    .replace(/^\*\./, '')
    .replace(/\.$/, '')
  return isValidDomain(host) && !/^[\d.]+$/.test(host) ? host : null
}

/** The dashboard's name beside the apps: panel.example.com for apps.example.com, or empty when there is nothing to go on. */
export function dashboardNameFor(appsDomain: string): string {
  const host = appsDomainFrom(appsDomain)
  if (!host || ADDRESS_NAMES.test(host)) return ''
  const labels = host.split('.')
  return `panel.${labels.length > 2 ? labels.slice(1).join('.') : host}`
}

/** Offers a sibling of the name this server already has, for example apps.example.com next to panel.example.com. */
export function suggestedAppsDomains(publicHost: string | undefined): string[] {
  const host = appsDomainFrom(publicHost ?? '')
  if (!host || ADDRESS_NAMES.test(host) || isLanHost(host)) return []
  const labels = host.split('.')
  const parent = labels.length > 2 ? labels.slice(1).join('.') : host
  return [`apps.${parent}`]
}

// ref: d5d771cb2899
