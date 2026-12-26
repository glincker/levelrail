import { useMemo, useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  DnsGlassIcon,
  MonitorGlassIcon,
  RouteGlassIcon,
  ServerGlassIcon,
  SparklesGlassIcon,
} from '@thesvg/ui-react'
import type { IngressSettings } from '../queries/domains'
import { domainsQueryOptions, useIngressDomainCheck } from '../queries/domains'
import { dnsZonesQueryOptions, useDnsCheck } from '../queries/dns'
import { previewDomainStatusQueryOptions } from '../queries/previewDomain'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import {
  buildDomainSuggestions,
  isDomainName,
  isIPAddress,
  matchDomainSuggestions,
  recordFor,
  resolveVerdict,
  type DomainSuggestionReason,
  type ResolveVerdict,
} from '../lib/domainSuggestions'
import { LoadError } from './LoadError'
import { StatusPill } from './kit/StatusPill'
import type { Tone } from './kit/tone'
import { SuggestInput, type SuggestItem } from './settingsKit/SuggestInput'
import { Button } from '@/components/ui/button'

const reasonIcon: Record<DomainSuggestionReason, typeof DnsGlassIcon> = {
  visiting: MonitorGlassIcon,
  serverHost: ServerGlassIcon,
  automatic: SparklesGlassIcon,
  zone: DnsGlassIcon,
  appsBase: DnsGlassIcon,
  previewZone: DnsGlassIcon,
  routed: RouteGlassIcon,
}

const verdictTone: Record<ResolveVerdict, Tone> = {
  here: 'success',
  elsewhere: 'danger',
  missing: 'warning',
  unknown: 'info',
}

// Addresses that mean "this server": what the saved-domain check expects,
// plus the public host or the address in the bar when either is an IP.
function useServerAddresses(publicHost?: string): string[] {
  const { data } = useIngressDomainCheck()
  return useMemo(() => {
    const out = new Set<string>()
    if (data?.configured) {
      for (const ip of [
        ...(data.expected_ipv4 ?? []),
        ...(data.expected_ipv6 ?? []),
      ])
        out.add(ip)
    }
    if (publicHost && isIPAddress(publicHost)) out.add(publicHost)
    const visiting = window.location.hostname
    if (isIPAddress(visiting) && visiting !== '127.0.0.1') out.add(visiting)
    return [...out]
  }, [data, publicHost])
}

function ResolveCheck({
  domain,
  expected,
  publicHost,
}: {
  domain: string
  expected: string[]
  publicHost?: string
}) {
  const { t } = useTranslation('ingressSettings')
  const { copied, copy } = useCopyToClipboard()
  const check = useDnsCheck(domain, 'A', '')
  if (check.isError)
    return (
      <LoadError error={check.error} onRetry={() => void check.refetch()} />
    )
  if (check.isPending) {
    return (
      <StatusPill
        size="sm"
        tone="neutral"
        live
        label={t('ingressPage.suggest.checking')}
      />
    )
  }
  const { verdict, values } = resolveVerdict(check.data.answers, expected)
  const record =
    verdict === 'here' ? undefined : recordFor(domain, expected, publicHost)
  const line = record ? `${record.name}. ${record.type} ${record.value}` : ''
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs" role="status">
      <StatusPill
        size="sm"
        tone={verdictTone[verdict]}
        label={t(`ingressPage.suggest.verdict.${verdict}`)}
        title={values.join(', ') || undefined}
      />
      {record ? (
        <>
          <span className="text-muted-foreground">
            {t('ingressPage.suggest.create')}
          </span>
          <code className="rounded-md border border-border bg-muted/50 px-1.5 py-0.5 font-mono text-foreground">
            {record.type} {record.name} {record.value}
          </code>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={
              copied
                ? t('ingressPage.suggest.copied')
                : t('ingressPage.suggest.copy')
            }
            onClick={() => {
              copy(line)
            }}
          >
            {copied ? (
              <CheckGlassIcon className="size-4" />
            ) : (
              <CopyGlassIcon className="size-4" />
            )}
          </Button>
        </>
      ) : null}
    </div>
  )
}

export interface PrimaryDomainFieldProps {
  id: string
  value: string
  onChange: (next: string) => void
  onBlur: () => void
  settings: IngressSettings
  invalid: boolean
}

/** Primary domain input that offers names the server already knows, and checks DNS before saving. */
export function PrimaryDomainField({
  id,
  value,
  onChange,
  onBlur,
  settings,
  invalid,
}: PrimaryDomainFieldProps) {
  const { t } = useTranslation('ingressSettings')
  const inputRef = useRef<HTMLInputElement>(null)
  const zones = useQuery({ ...dnsZonesQueryOptions(), retry: false })
  const routed = useQuery({ ...domainsQueryOptions(), retry: false })
  const preview = useQuery({
    ...previewDomainStatusQueryOptions(),
    retry: false,
  })
  const expected = useServerAddresses(settings.public_host)

  const all = useMemo(
    () =>
      buildDomainSuggestions({
        current: settings.primary_domain ?? '',
        visitingHost: window.location.hostname,
        publicHost: settings.public_host,
        fallbackDomainsEnabled: settings.fallback_domains_enabled,
        appsBaseDomain: settings.apps_base_domain,
        zones: zones.data?.zones.map((z) => ({
          name: z.name,
          provider: z.provider,
        })),
        previewZone: preview.data?.enabled ? preview.data.zone : undefined,
        routedDomains: routed.data?.map((d) => d.domain),
      }),
    [settings, zones.data, routed.data, preview.data],
  )
  const items: SuggestItem[] = matchDomainSuggestions(all, value)
    .slice(0, 8)
    .map((s) => {
      const Icon = reasonIcon[s.reason]
      return {
        key: `${s.reason}:${s.value}`,
        value: s.value,
        caretStart: s.suffix,
        reason: t(`ingressPage.suggest.reason.${s.reason}`, {
          provider: s.provider ?? '',
        }),
        icon: <Icon size="1em" />,
        status:
          s.reason === 'visiting' || s.reason === 'automatic' ? (
            <StatusPill
              size="sm"
              tone="success"
              label={t('ingressPage.suggest.live')}
            />
          ) : s.suffix ? (
            <StatusPill
              size="sm"
              tone="neutral"
              label={t('ingressPage.suggest.addName')}
            />
          ) : undefined,
      }
    })

  const typed = value.trim().toLowerCase()
  const debounced = useDebouncedValue(typed, 600)
  const checkable =
    debounced !== '' &&
    debounced === typed &&
    isDomainName(debounced) &&
    debounced !== (settings.primary_domain ?? '').toLowerCase()

  return (
    <div className="w-full space-y-2 sm:w-80">
      <SuggestInput
        id={id}
        ref={inputRef}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
        onBlur={onBlur}
        items={items}
        listLabel={t('ingressPage.suggest.list')}
        onPick={(item) => {
          onChange(item.value)
          // A zone row fills ".zone" and leaves the caret in front for the name.
          if (item.caretStart) {
            requestAnimationFrame(() => {
              inputRef.current?.focus()
              inputRef.current?.setSelectionRange(0, 0)
            })
          }
        }}
        className="w-full"
        placeholder={t('ingressPage.suggest.placeholder')}
        aria-invalid={invalid || undefined}
        inputMode="url"
        spellCheck={false}
      />
      {checkable ? (
        <ResolveCheck
          domain={debounced}
          expected={expected}
          publicHost={settings.public_host}
        />
      ) : null}
    </div>
  )
}

// ref: 95b16634581a
