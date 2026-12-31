import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CopyGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import {
  isDomainName,
  recordFor,
  resolveVerdict,
} from '../../lib/domainSuggestions'
import { useDnsCheck } from '../../queries/dns'
import { useServerAddress } from '../../queries/serverAddress'

const DEBOUNCE_MS = 600

// Each checked name is a live lookup on several resolvers.
const MAX_CHECKED = (() => {
  const n = Number(import.meta.env.VITE_DOMAIN_DNS_HINT_MAX)
  return Number.isFinite(n) && n > 0 ? n : 5
})()

// Cloudflare's published proxy ranges (cloudflare.com/ips), IPv4 and IPv6.
const PROXY_V4: [string, number][] = [
  ['173.245.48.0', 20],
  ['103.21.244.0', 22],
  ['103.22.200.0', 22],
  ['103.31.4.0', 22],
  ['141.101.64.0', 18],
  ['108.162.192.0', 18],
  ['190.93.240.0', 20],
  ['188.114.96.0', 20],
  ['197.234.240.0', 22],
  ['198.41.128.0', 17],
  ['162.158.0.0', 15],
  ['104.16.0.0', 13],
  ['104.24.0.0', 14],
  ['172.64.0.0', 13],
  ['131.0.72.0', 22],
]
const PROXY_V6 = /^(2400:cb00|2606:4700|2803:f800|2405:b500|2405:8100):/i

function toInt(ip: string): number {
  return ip.split('.').reduce((n, part) => n * 256 + Number(part), 0)
}

function isProxyAddress(ip: string): boolean {
  if (ip.includes(':')) return PROXY_V6.test(ip)
  const value = toInt(ip)
  return PROXY_V4.some(([base, bits]) => {
    const size = 2 ** (32 - bits)
    return Math.floor(value / size) === Math.floor(toInt(base) / size)
  })
}

type Tone = 'ok' | 'warn' | 'muted'

const TONE_CLASS: Record<Tone, string> = {
  ok: 'text-success',
  warn: 'text-tone-warning',
  muted: 'text-muted-foreground',
}

function Line({
  tone,
  name,
  children,
}: {
  tone: Tone
  name?: string
  children: ReactNode
}) {
  const Icon =
    tone === 'ok'
      ? CircleCheckGlassIcon
      : tone === 'warn'
        ? TriangleAlertGlassIcon
        : CircleAlertGlassIcon
  return (
    <li className="flex items-start gap-1.5 text-xs">
      <Icon
        className={`mt-0.5 size-4 shrink-0 ${TONE_CLASS[tone]}`}
        aria-hidden="true"
      />
      <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1.5 wrap-anywhere">
        {name ? <span className="font-mono">{name}</span> : null}
        {children}
      </span>
    </li>
  )
}

function MissingRecord({
  type,
  name,
  value,
}: {
  type: string
  name: string
  value: string
}) {
  const { t } = useTranslation('domains')
  const { copied, copy } = useCopyToClipboard()
  return (
    <>
      <code className="rounded-sm bg-muted px-1 font-mono break-all">
        {type} {name} {value}
      </code>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={copied ? t('dnsHint.copied') : t('dnsHint.copy', { value })}
        onClick={() => {
          copy(value)
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-4" />
        ) : (
          <CopyGlassIcon className="size-4" />
        )}
      </Button>
    </>
  )
}

function DomainHint({ domain, name }: { domain: string; name?: string }) {
  const { t } = useTranslation('domains')
  const server = useServerAddress()
  const expected = [server.data?.ipv4, server.data?.ipv6].filter(
    (v): v is string => Boolean(v),
  )
  const type = !server.data?.ipv4 && server.data?.ipv6 ? 'AAAA' : 'A'
  const check = useDnsCheck(server.isPending ? '' : domain, type, '')

  const say = (tone: Tone, text: string) => (
    <Line tone={tone} name={name}>
      <span>{text}</span>
    </Line>
  )
  if (server.isPending || (check.isPending && !check.isError)) {
    return say('muted', t('dnsHint.checking'))
  }
  const answered = check.data?.answers.filter(
    (a) => a.source === 'resolver' && !a.error,
  )
  if (check.isError || !answered?.length) {
    return say('muted', t('dnsHint.unknown'))
  }
  const { verdict, values } = resolveVerdict(answered, expected)
  if (verdict === 'here') return say('ok', t('dnsHint.here'))
  if (values.length > 0 && values.every(isProxyAddress)) {
    return say('muted', t('dnsHint.proxied'))
  }
  if (expected.length === 0) return say('muted', t('dnsHint.noAddress'))
  if (verdict === 'missing') {
    const record = recordFor(domain, expected)
    return (
      <Line tone="muted" name={name}>
        <span>{t('dnsHint.missing')}</span>
        {record ? <MissingRecord {...record} /> : null}
      </Line>
    )
  }
  return say(
    'warn',
    t('dnsHint.elsewhere', {
      actual: values.join(', '),
      expected: expected.join(', '),
    }),
  )
}

/** Live DNS state for names still being typed. It informs and never blocks. */
export function LiveDnsHint({ domains }: { domains: readonly string[] }) {
  const { t } = useTranslation('domains')
  const typed = domains.map((d) => d.trim().toLowerCase()).filter(isDomainName)
  // Debounced here, so a name added to the list is not looked up per key.
  const settled = useDebouncedValue(typed.join('\n'), DEBOUNCE_MS).split('\n')
  const shown = typed.filter((d) => settled.includes(d))
  if (shown.length === 0) return null
  const many = typed.length > 1
  const hidden = shown.length - MAX_CHECKED
  return (
    <ul
      className="space-y-1"
      aria-live="polite"
      aria-label={t('dnsHint.label')}
    >
      {shown.slice(0, MAX_CHECKED).map((d) => (
        <DomainHint key={d} domain={d} name={many ? d : undefined} />
      ))}
      {hidden > 0 ? (
        <li className="text-xs text-muted-foreground">
          {t('dnsHint.more', { count: hidden })}
        </li>
      ) : null}
    </ul>
  )
}

// ref: 98e31a3f6a9d
