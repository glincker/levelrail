import { useQuery } from '@tanstack/react-query'
import { ADDRESS_NAMES, appsDomainFrom } from '../../lib/appsDomain'
import { isPrivateHost } from '../../lib/urlReachability'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import type { EmailProvider } from '../../queries/emailProviders'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import type { PresetId } from './emailProviderPresets'
import { EMAIL_RE } from './useEmailSuggestions'

export type SenderService = Exclude<PresetId, 'ses_smtp'>

const HOST_SERVICES: Record<string, SenderService> = {
  'smtp.gmail.com': 'gmail',
  'smtp.office365.com': 'microsoft365',
  'smtp-relay.brevo.com': 'brevo',
  'smtp.mailgun.org': 'mailgun',
}

// Pages about proving a domain to the service, not about any particular record.
export const DOMAIN_VERIFY_URLS: Partial<Record<SenderService, string>> = {
  resend: 'https://resend.com/docs/dashboard/domains/introduction',
  ses: 'https://docs.aws.amazon.com/ses/latest/dg/creating-identities.html',
  postmark:
    'https://postmarkapp.com/support/article/1046-how-do-i-verify-a-domain',
  sendgrid:
    'https://www.twilio.com/docs/sendgrid/ui/account-and-settings/how-to-set-up-domain-authentication',
  mailgun:
    'https://help.mailgun.com/hc/en-us/articles/32884702360603-Domain-Verification-Setup-Guide',
  brevo: 'https://help.brevo.com/hc/en-us/articles/12163873383186',
}

const FREE_MAILBOXES: ReadonlySet<string> = new Set([
  'gmail.com',
  'googlemail.com',
  'outlook.com',
  'hotmail.com',
  'live.com',
  'msn.com',
  'yahoo.com',
  'icloud.com',
  'me.com',
  'aol.com',
  'proton.me',
  'protonmail.com',
  'gmx.com',
  'gmx.de',
  'mail.ru',
  'yandex.ru',
  'qq.com',
  '163.com',
])

const EXAMPLE_HOSTS =
  /(^|\.)(example\.(com|net|org)|your-domain\.com)$|\.(example|test|invalid)$/
const COMPOUND_SUFFIX = /\.(co|com|net|org|ac|gov|edu)\.[a-z]{2}$/

function verifiable(host: string): string | null {
  const bare = appsDomainFrom(host)
  if (!bare || ADDRESS_NAMES.test(bare) || isPrivateHost(bare)) return null
  return EXAMPLE_HOSTS.test(bare) ? null : bare
}

/** The domain the operator owns behind a server name: example.co for panel.example.co. */
export function ownDomainOf(host: string | undefined): string | null {
  const bare = verifiable(host ?? '')
  if (!bare) return null
  const labels = bare.split('.')
  const keep = COMPOUND_SUFFIX.test(bare) ? 3 : 2
  return labels.length > keep ? labels.slice(1).join('.') : bare
}

export function senderServiceOf(
  p: Pick<EmailProvider, 'backend' | 'smtp_host'>,
): SenderService {
  if (p.backend === 'ses_smtp') return 'ses'
  if (p.backend !== 'smtp') return p.backend
  return HOST_SERVICES[(p.smtp_host ?? '').toLowerCase()] ?? 'smtp'
}

export function isMailboxService(service: SenderService): boolean {
  return service === 'gmail' || service === 'microsoft365'
}

/** The domain of an address the service will refuse because nobody can verify it there. */
export function rejectedDomain(
  service: SenderService,
  address: string,
): string | null {
  const value = address.trim()
  if (service === 'smtp' || isMailboxService(service) || !EMAIL_RE.test(value))
    return null
  const domain = (value.split('@')[1] ?? '').toLowerCase()
  return FREE_MAILBOXES.has(domain) || !verifiable(domain) ? domain : null
}

export interface SenderAdvice {
  service: SenderService
  /** Address to prefill, or null when nothing honest can be offered. */
  recommended: string | null
  alternatives: string[]
  /** The operator's domain the addresses sit on; null for mailbox services. */
  domain: string | null
  /** Mail subdomain worth sending from, when not already on one. */
  subdomain: string | null
}

export function adviseSender(
  provider: Pick<
    EmailProvider,
    'backend' | 'smtp_host' | 'smtp_username' | 'mailgun_domain'
  >,
  hosts: (string | undefined)[],
): SenderAdvice {
  const service = senderServiceOf(provider)
  const username = (provider.smtp_username ?? '').trim()
  const login = EMAIL_RE.test(username) ? username : null
  const none = { service, alternatives: [], domain: null, subdomain: null }
  if (isMailboxService(service) || (service === 'smtp' && login))
    return { ...none, recommended: login }
  // A Mailgun sending domain is one the operator already chose there.
  const chosen =
    service === 'mailgun' ? verifiable(provider.mailgun_domain ?? '') : null
  const domain =
    chosen ?? hosts.map((h) => ownDomainOf(h)).find((d) => d !== null) ?? null
  if (!domain) return { ...none, recommended: null }
  const subdomain =
    chosen || domain.startsWith('mail.') ? null : `mail.${domain}`
  return {
    service,
    domain,
    subdomain,
    recommended: `notifications@${domain}`,
    alternatives: [
      `noreply@${domain}`,
      ...(subdomain ? [`notifications@${subdomain}`] : []),
    ],
  }
}

/** useSenderAdvice is null until the server's names are known, so no guess flashes first. */
export function useSenderAdvice(
  provider: Parameters<typeof adviseSender>[0] | undefined,
): SenderAdvice | null {
  const https = useQuery(httpsStatusQueryOptions())
  const ingress = useQuery(ingressSettingsQueryOptions())
  if (!provider || https.isLoading || ingress.isLoading) return null
  return adviseSender(provider, [
    https.data?.domain,
    https.data?.public_host,
    ingress.data?.primary_domain,
    ingress.data?.apps_base_domain,
  ])
}

// ref: ebda6d385265
