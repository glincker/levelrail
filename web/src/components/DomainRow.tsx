import { LoadError } from '@/components/LoadError'
// build: 1d1ad4741a05

import { TruncatedText } from '@/components/ui/TruncatedText'
import { Link } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  ClockGlassIcon,
  CopyGlassIcon,
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  FileSearchGlassIcon,
  LockGlassIcon,
  RefreshCwGlassIcon,
  ArrowRightGlassIcon,
  PencilGlassIcon,
  SettingsGlassIcon,
  ShieldCheckGlassIcon,
  StarGlassIcon,
  TrashGlassIcon,
  UnlinkGlassIcon,
  SignpostGlassIcon,
  StethoscopeGlassIcon,
  TriangleAlertGlassIcon,
  WrenchGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { TFunction } from 'i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  certExpiryDate,
  certExpiryLabel,
  certRenewalBadge,
  effectiveDomainCert,
  isInternalCert,
  isProxyManagedCert,
} from '../lib/certStatus'
import { acmeFailureKey } from '../lib/acmeFailureKey'
import { cn } from '../lib/utils'
import {
  TLS_BAR_DAYS,
  TLS_TONE_CLASS,
  tlsDaysText,
  tlsTone,
} from '../lib/domainTls'
import { ShareBar } from './kit/ShareBar'
import { DetachHost } from './domainAttach/DomainAttachActions'
import { RenewCertButton } from './domains/RenewCertButton'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'
import { CertTruthBadge } from './CertTruthBadge'
import type { CertificateStatus } from '../queries/certificates'
import { domainCheckQueryOptions, recheckDomain } from '../queries/domainCheck'
import type { DomainCheckResult } from '../queries/domainCheck'
import {
  useDomainSearchVisibility,
  useSetDomainSearchVisibility,
} from '../queries/domainSearchVisibility'
import {
  ingressSettingsQueryOptions,
  useUpdateIngressSettings,
  type Domain,
} from '../queries/domains'
import { canParkOrMove, isPrimaryDomain } from '../lib/domainLifecycle'
import {
  DeleteDomainDialog,
  MoveDomainDialog,
  ParkDomainDialog,
} from './domains/DomainLifecycleDialogs'
import { RenameDomainDialog } from './domains/RenameDomainDialog'
import { domainScope, isStandaloneDomain } from '../lib/standaloneDomain'
import { isEnforced } from '../lib/domainEnforcement'
import type { TrafficControl } from '../lib/domainEnforcement'
import { DomainDnsRecordDialog } from './DomainDnsRecordDialog'
import { DomainIssueFix } from './DomainIssueFix'
import { DomainDnsStatusBadge } from './DomainDnsStatusBadge'
import { DomainWatchChip } from './domains/DomainWatchChip'
import { DomainDiagnoseDialog } from './domains/DomainDiagnoseDialog'

import {
  StandaloneRowActions,
  StandaloneTargetCell,
} from './domains/StandaloneRowParts'
import { CopyAsCommand } from './CopyAsCommand'
import {
  LazyCloudflareApexActions,
  LazyCloudflareBadge,
} from './cloudflareSource/lazy'
import { useDomainUrl } from './overview/useAppUrl'

const FLAGS: {
  key: keyof Pick<
    Domain,
    'waf_enabled' | 'has_redirect' | 'maintenance_enabled' | 'has_basic_auth'
  >
  control: TrafficControl
  icon: UiIcon
  label:
    | 'page.flag.waf'
    | 'page.flag.redirect'
    | 'page.flag.maintenance'
    | 'page.flag.basicAuth'
}[] = [
  {
    key: 'waf_enabled',
    control: 'waf',
    icon: ShieldCheckGlassIcon,
    label: 'page.flag.waf',
  },
  {
    key: 'has_redirect',
    control: 'redirect',
    icon: SignpostGlassIcon,
    label: 'page.flag.redirect',
  },
  {
    key: 'maintenance_enabled',
    control: 'maintenance',
    icon: WrenchGlassIcon,
    label: 'page.flag.maintenance',
  },
  {
    key: 'has_basic_auth',
    control: 'basic_auth',
    icon: LockGlassIcon,
    label: 'page.flag.basicAuth',
  },
]

function dnsStepWarning(
  dns: DomainCheckResult | undefined,
  t: TFunction<'domains'>,
): { text: string; title: string; dns: true } | null {
  if (dns?.status === 'not_resolving') {
    const text = t('page.dns.notResolvingHint')
    return { text, title: text, dns: true }
  }
  if (dns?.status === 'resolves_elsewhere') {
    const all = dns.resolved_hosts ?? []
    const full =
      all.length > 0
        ? t('page.dns.elsewhereHint', { hosts: all.join(', ') })
        : t('page.dns.elsewhereHintNoHosts')
    const first = all[0]
    const host = first && all.length > 1 ? `${first} +${all.length - 1}` : first
    const text = host ? t('page.dns.elsewhereShort', { host }) : full
    return { text, title: full, dns: true }
  }
  return null
}

// First problem wins, so a row carries at most one inline warning.
function inlineWarning(
  domain: Domain,
  cert: CertificateStatus | undefined,
  dns: DomainCheckResult | undefined,
  t: TFunction<'domains'>,
  dnsRefused: string,
): { text: string; title: string; dns?: boolean } | null {
  const issue = domain.issues?.[0]
  if (issue) {
    const text = t(`page.issue.${issue.code}`, { defaultValue: issue.message })
    return { text, title: issue.message }
  }
  const proxyOwned =
    domain.tls_owner === 'proxy' || domain.tls_owner === 'tunnel'
  // ACME cannot pass before DNS points here, so a DNS fix is the first step.
  const dnsWarning = dnsStepWarning(dns, t)
  if (dnsWarning) return dnsWarning
  const failure = proxyOwned
    ? undefined
    : (cert?.acme_failure ?? domain.acme_failure)
  if (failure) {
    // The server's generic action cannot name a refused DNS token.
    const text =
      acmeFailureKey(failure.error || failure.reason) === 'dns_permission'
        ? dnsRefused
        : t(`acme.action.${failure.action}`)
    return { text, title: `${failure.error}\n${text}` }
  }
  if (!dns) return null
  if (dns.expected_private && !proxyOwned) {
    const text = t('page.dns.privateHint')
    return { text, title: text }
  }
  return null
}

function SearchVisibilityCell({ domain }: { domain: Domain }) {
  const { t } = useTranslation('domains')
  const { data, isLoading, error, refetch } = useDomainSearchVisibility(
    domainScope(domain),
    domain.domain,
  )
  const set = useSetDomainSearchVisibility(domainScope(domain), domain.domain)
  if (isLoading) return <Skeleton className="h-5 w-9" />
  // A failed read must not look like "visible to search engines".
  if (error && !data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data) {
    return <span className="text-xs text-muted-foreground/60">-</span>
  }
  const visible = !data.hidden
  return (
    <Switch
      size="sm"
      checked={visible}
      disabled={set.isPending}
      aria-label={t('page.visibility.toggle', { domain: domain.domain })}
      title={
        visible ? t('page.visibility.visible') : t('page.visibility.hidden')
      }
      onCheckedChange={(next) => {
        set.mutate(!next, {
          onError: () => {
            toast.add({
              title: t('page.visibility.failed', { domain: domain.domain }),
              type: 'error',
            })
          },
        })
      }}
    />
  )
}

function CertCell({
  domain,
  cert,
}: {
  domain: Domain
  cert?: CertificateStatus
}) {
  useTranslation('certStatus', { useSuspense: false })
  const { t } = useTranslation('domains')
  const { t: tp } = useTranslation('domainProxy')
  const { t: tr } = useTranslation('domainReach')
  if (!cert && domain.tls_owner === 'proxy') {
    return <Badge variant="info">{tp('proxyManaged.badge')}</Badge>
  }
  if (domain.tls_owner === 'tunnel') {
    return (
      <Badge variant="info" title={tr('tls.hint')}>
        {tr('tls.badge')}
      </Badge>
    )
  }
  if (domain.fallback) {
    return (
      <Badge variant="destructive" title={t('page.cert.fallbackHint')}>
        <TriangleAlertGlassIcon size="1em" aria-hidden />
        {t('page.cert.fallback')}
      </Badge>
    )
  }
  const renewal = cert ? certRenewalBadge(cert) : null
  // One chip per row; fixing the certificate lives on the domain page.
  if (renewal) {
    return (
      <Badge variant="destructive" title={renewal.hint}>
        {renewal.label}
      </Badge>
    )
  }
  if (cert) {
    return (
      <CertTruthBadge
        cert={cert}
        showDays={false}
        showRenewal={cert.last_renewal?.result === 'failed'}
      />
    )
  }
  return domain.acme_failure ? (
    <Badge variant="destructive">{t('page.cert.failed')}</Badge>
  ) : (
    <span className="text-xs text-muted-foreground/70">
      {t('page.cert.none')}
    </span>
  )
}

function daysClass(daysLeft: number | undefined): string {
  return daysLeft === undefined
    ? 'text-muted-foreground'
    : TLS_TONE_CLASS[tlsTone(daysLeft)]
}

// One short line under the certificate badge; the renew note sits in the tooltip.
function ExpiryLine({
  cert,
  daysLeft,
}: {
  cert?: CertificateStatus
  daysLeft?: number
}) {
  useTranslation('certStatus', { useSuspense: false })
  const { t } = useTranslation('domains')
  const days =
    daysLeft === undefined
      ? undefined
      : (() => {
          const { key, count } = tlsDaysText(daysLeft)
          return t(key, { count })
        })()
  if (!cert) {
    return days === undefined ? null : (
      <TruncatedText
        as="span"
        text={days}
        className={cn('block max-w-full truncate text-xs', daysClass(daysLeft))}
      />
    )
  }
  if (isInternalCert(cert)) return null
  const renews =
    cert.source === 'custom'
      ? t('page.cert.renewsManual')
      : isProxyManagedCert(cert)
        ? t('page.cert.renewsProxy')
        : t('page.cert.renewsAuto')
  const dayText = days ?? certExpiryLabel(cert.not_after)
  const full = t('page.cert.expiryLine', {
    date: certExpiryDate(cert.not_after),
    days: dayText,
  })
  // In a narrow column only the days show; the full text stays for readers and the tooltip.
  return (
    <span
      className={cn('block max-w-full truncate text-xs', daysClass(daysLeft))}
      title={`${cert.not_after}\n${renews}`}
    >
      <span className="sr-only @xs:not-sr-only">{full}</span>
      <span aria-hidden="true" className="@xs:hidden">
        {dayText}
      </span>
    </span>
  )
}

type Lifecycle = 'rename' | 'park' | 'move' | 'delete' | 'detach'

function RowActions({
  domain,
  onShowRecord,
  onRecheck,
  onDiagnose,
  onLifecycle,
}: {
  domain: Domain
  onShowRecord: () => void
  onRecheck: () => void
  onDiagnose: () => void
  onLifecycle: (kind: Lifecycle) => void
}) {
  const { t } = useTranslation('domains')
  const { t: tAttach } = useTranslation('domainAttach')
  const { copied, copy } = useCopyToClipboard()
  const { data: ingress } = useQuery(ingressSettingsQueryOptions())
  const setPrimary = useUpdateIngressSettings()
  const primary = isPrimaryDomain(domain.domain, ingress?.primary_domain)
  const manageable = canParkOrMove(domain)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="justify-self-end"
            aria-label={t('page.row.actions', { domain: domain.domain })}
          />
        }
      >
        <EllipsisGlassIcon size="1.4em" />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem
          render={
            <Link
              to="/apps/$name/domains/$domain"
              params={{ name: domainScope(domain), domain: domain.domain }}
            />
          }
        >
          <SettingsGlassIcon size="1.4em" />
          {t('page.row.details')}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onShowRecord}>
          <FileSearchGlassIcon size="1.4em" />
          {t('page.row.dnsRecord')}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onDiagnose}>
          <StethoscopeGlassIcon size="1.4em" />
          {t('page.row.diagnose')}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onRecheck}>
          <RefreshCwGlassIcon size="1.4em" />
          {t('page.row.recheck')}
        </DropdownMenuItem>
        <DropdownMenuItem
          onClick={() => {
            copy(domain.domain)
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" />
          ) : (
            <CopyGlassIcon size="1.4em" />
          )}
          {copied ? t('page.row.copied') : t('page.row.copy')}
        </DropdownMenuItem>
        <DropdownMenuItem
          render={
            <Link
              to="/apps/$name/domains"
              params={{ name: domain.service_name }}
            />
          }
        >
          <SettingsGlassIcon size="1.4em" />
          {t('page.row.manage')}
        </DropdownMenuItem>
        {ingress && !primary ? (
          <DropdownMenuItem
            disabled={setPrimary.isPending}
            onClick={() => {
              setPrimary.mutate({ ...ingress, primary_domain: domain.domain })
            }}
          >
            <StarGlassIcon size="1.4em" />
            {t('page.row.setPrimary')}
          </DropdownMenuItem>
        ) : null}
        {manageable ? (
          <>
            <DropdownMenuItem
              onClick={() => {
                onLifecycle('rename')
              }}
            >
              <PencilGlassIcon size="1.4em" />
              {t('page.row.rename')}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                onLifecycle('move')
              }}
            >
              <ArrowRightGlassIcon size="1.4em" />
              {t('page.row.move')}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                onLifecycle('park')
              }}
            >
              <UnlinkGlassIcon size="1.4em" />
              {t('page.row.park')}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                onLifecycle('detach')
              }}
            >
              <UnlinkGlassIcon size="1.4em" />
              {tAttach('detachRow')}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                onLifecycle('delete')
              }}
            >
              <TrashGlassIcon size="1.4em" />
              {t('page.row.delete')}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// Plain query, no polling: one row per visible domain must stay cheap.
function useDomainDns(domain: Domain) {
  return useQuery({
    ...domainCheckQueryOptions(domainScope(domain), domain.domain),
    staleTime: 60_000,
  })
}

const NAME_LINK =
  'max-w-full min-w-0 truncate font-mono text-sm font-medium text-foreground hover:underline'

export function DomainNameCell({
  domain,
  cert: storedCert,
}: {
  domain: Domain
  cert?: CertificateStatus
}) {
  const cert = effectiveDomainCert(domain, storedCert)
  const { t } = useTranslation('domains')
  const dns = useDomainDns(domain)
  const { data: ingress } = useQuery(ingressSettingsQueryOptions())
  const toUrl = useDomainUrl()
  const isPrimary = isPrimaryDomain(domain.domain, ingress?.primary_domain)
  const { t: th } = useTranslation('https')
  const warning = inlineWarning(
    domain,
    cert,
    dns.data,
    t,
    th('certHub.acmeFail.dns_permission'),
  )
  const flags = FLAGS.filter((flag) => domain[flag.key])
  const [recordOpen, setRecordOpen] = useState(false)
  const [diagnoseOpen, setDiagnoseOpen] = useState(false)
  // Only rows with a visible problem get the one-click action.
  const failing =
    warning !== null ||
    Boolean(domain.issues?.length) ||
    Boolean(domain.acme_failure)

  return (
    <div className="min-w-0">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
        {domain.kind === 'cloudflare' ? (
          <TruncatedText
            as={Link}
            tagProps={{
              to: '/domains/$domain',
              params: { domain: domain.domain },
              search: { app: '' },
            }}
            text={domain.domain}
            className={NAME_LINK}
          />
        ) : isStandaloneDomain(domain) ? (
          <TruncatedText
            as={Link}
            tagProps={{
              to: '/domains/$domain',
              params: { domain: domain.domain },
              search: { app: domainScope(domain) },
            }}
            text={domain.domain}
            className={NAME_LINK}
          />
        ) : (
          <TruncatedText
            as={Link}
            tagProps={{
              to: '/apps/$name/domains/$domain',
              params: { name: domainScope(domain), domain: domain.domain },
            }}
            text={domain.domain}
            className={NAME_LINK}
          />
        )}
        <a
          href={toUrl(domain.domain.replace(/^\*\./, ''))}
          target="_blank"
          rel="noreferrer noopener"
          aria-label={t('page.row.open', { domain: domain.domain })}
          className="shrink-0 p-1.5 text-muted-foreground hover:text-foreground max-sm:-m-2 max-sm:p-2.5"
        >
          <ExternalLinkGlassIcon className="size-4.5" aria-hidden="true" />
        </a>
        {isPrimary ? (
          <Badge variant="info">{t('page.row.primary')}</Badge>
        ) : null}
        {domain.automatic ? (
          <Badge variant="outline">{t('page.row.automatic')}</Badge>
        ) : null}
        <LazyCloudflareBadge row={domain} withHubLink />
        {domain.domain.startsWith('*.') ? (
          <Badge variant="outline" title={t('page.row.wildcardHint')}>
            {t('page.row.wildcard')}
          </Badge>
        ) : null}
        {flags.map((flag) => {
          const enforced = isEnforced(domain.enforcement, flag.control)
          const label = enforced
            ? t(flag.label)
            : t('enforcement.flagTitle', { label: t(flag.label) })
          return (
            <span
              key={flag.key}
              className={
                enforced
                  ? 'shrink-0 text-muted-foreground'
                  : 'shrink-0 text-tone-warning'
              }
              title={label}
            >
              <flag.icon className="size-4.5" aria-hidden="true" />
              <span className="sr-only">{label}</span>
            </span>
          )
        })}
      </div>
      {warning ? (
        <p
          className="mt-0.5 flex min-w-0 items-center gap-1 text-xs text-muted-foreground"
          title={warning.title}
        >
          <ClockGlassIcon
            className="size-4.5 shrink-0 text-tone-warning"
            aria-hidden="true"
          />
          <TruncatedText text={warning.text} />
          {warning.dns ? (
            <Button
              type="button"
              size="xs"
              variant="outline"
              className="shrink-0"
              aria-label={t('page.dns.fixLabel', { domain: domain.domain })}
              onClick={() => {
                setRecordOpen(true)
              }}
            >
              {t('page.dns.fix')}
            </Button>
          ) : null}
        </p>
      ) : null}
      {domain.issues?.[0] ? (
        <DomainIssueFix domain={domain} issue={domain.issues[0]} />
      ) : null}
      {failing ? (
        <Button
          type="button"
          size="xs"
          variant="outline"
          className="mt-1"
          aria-haspopup="dialog"
          onClick={() => {
            setDiagnoseOpen(true)
          }}
        >
          <StethoscopeGlassIcon size="1.4em" aria-hidden="true" />
          {t('page.row.diagnose')}
        </Button>
      ) : null}
      {diagnoseOpen ? (
        <DomainDiagnoseDialog
          domain={domain.domain}
          onClose={() => {
            setDiagnoseOpen(false)
          }}
        />
      ) : null}
      {recordOpen ? (
        <DomainDnsRecordDialog
          appName={domainScope(domain)}
          domain={domain.domain}
          onClose={() => {
            setRecordOpen(false)
          }}
        />
      ) : null}
    </div>
  )
}

export function DomainTargetCell({ domain }: { domain: Domain }) {
  if (isStandaloneDomain(domain))
    return <StandaloneTargetCell domain={domain} />
  return (
    <TruncatedText
      as={Link}
      tagProps={{ to: '/apps/$name', params: { name: domain.service_name } }}
      text={domain.service_name}
      className="text-sm text-muted-foreground hover:text-foreground hover:underline"
    />
  )
}

export function DomainDnsCell({ domain }: { domain: Domain }) {
  const dns = useDomainDns(domain)
  return (
    <div className="flex flex-wrap items-center gap-1">
      <DomainDnsStatusBadge status={dns.data?.status} />
      <DomainWatchChip domain={domain.domain} />
    </div>
  )
}

// Renew only applies to certificates this server issues over ACME for an app.
function canRenew(domain: Domain, cert?: CertificateStatus): boolean {
  if (!cert || isStandaloneDomain(domain) || isInternalCert(cert)) return false
  if (cert.source !== 'acme' || isProxyManagedCert(cert)) return false
  return cert.status !== 'healthy' || cert.renewal === 'stalled'
}

function ExpiryBar({
  cert,
  daysLeft,
}: {
  cert?: CertificateStatus
  daysLeft?: number
}) {
  const { t } = useTranslation('domains')
  if (daysLeft === undefined || (cert && isInternalCert(cert))) return null
  const tone = tlsTone(daysLeft)
  const { key, count } = tlsDaysText(daysLeft)
  return (
    <ShareBar
      value={daysLeft}
      max={TLS_BAR_DAYS}
      tone={tone}
      label={t(key, { count })}
      className="max-w-40"
    />
  )
}

export function DomainCertCell({
  domain,
  cert,
}: {
  domain: Domain
  cert?: CertificateStatus
}) {
  const effective = effectiveDomainCert(domain, cert)
  return (
    <div className="@container flex w-full min-w-0 flex-col items-start gap-1">
      <CertCell domain={domain} cert={effective} />
      <ExpiryLine cert={effective} daysLeft={domain.tls_days_left} />
      <ExpiryBar cert={effective} daysLeft={domain.tls_days_left} />
      {canRenew(domain, effective) ? (
        <RenewCertButton app={domain.service_name} domain={domain.domain} />
      ) : null}
    </div>
  )
}

export function DomainEnvironmentCell({ domain }: { domain: Domain }) {
  if (!domain.environment) {
    return <span className="text-xs text-muted-foreground/60">-</span>
  }
  return <TruncatedText text={domain.environment} className="text-xs" />
}

export { SearchVisibilityCell as DomainVisibilityCell }

export function DomainRowActions({ domain }: { domain: Domain }) {
  const queryClient = useQueryClient()
  const [recordOpen, setRecordOpen] = useState(false)
  const [diagnoseOpen, setDiagnoseOpen] = useState(false)
  const [lifecycle, setLifecycle] = useState<Lifecycle | null>(null)
  const closeLifecycle = (open: boolean) => {
    if (!open) setLifecycle(null)
  }
  const onShowRecord = () => {
    setRecordOpen(true)
  }
  const onDiagnose = () => {
    setDiagnoseOpen(true)
  }
  const onRecheck = () => {
    void recheckDomain(queryClient, domainScope(domain), domain.domain)
  }

  return (
    <>
      {domain.kind === 'cloudflare' ? (
        <LazyCloudflareApexActions
          hostname={domain.domain}
          zoneId={domain.zone_id}
        />
      ) : isStandaloneDomain(domain) ? (
        <StandaloneRowActions
          domain={domain}
          onShowRecord={onShowRecord}
          onRecheck={onRecheck}
          onDiagnose={onDiagnose}
        />
      ) : (
        <span className="flex items-center gap-1 justify-self-end">
          <CopyAsCommand
            subject={domain.domain}
            actions={[
              {
                kind: 'domain.check',
                app: domain.service_name,
                domain: domain.domain,
              },
              {
                kind: 'cert.renew',
                app: domain.service_name,
                domain: domain.domain,
              },
              {
                kind: 'domain.remove',
                app: domain.service_name,
                domain: domain.domain,
              },
            ]}
          />
          <RowActions
            domain={domain}
            onShowRecord={onShowRecord}
            onRecheck={onRecheck}
            onDiagnose={onDiagnose}
            onLifecycle={setLifecycle}
          />
        </span>
      )}
      {lifecycle === 'detach' ? (
        <DetachHost
          appId={domain.service_name}
          hostname={domain.domain}
          onClose={() => setLifecycle(null)}
        />
      ) : null}
      {lifecycle === 'rename' ? (
        <RenameDomainDialog
          app={domain.service_name}
          domain={domain.domain}
          open
          onOpenChange={closeLifecycle}
        />
      ) : null}
      {lifecycle === 'park' ? (
        <ParkDomainDialog
          app={domain.service_name}
          domain={domain.domain}
          open
          onOpenChange={closeLifecycle}
        />
      ) : null}
      {lifecycle === 'move' ? (
        <MoveDomainDialog
          from={domain.service_name}
          domain={domain.domain}
          open
          onOpenChange={closeLifecycle}
        />
      ) : null}
      {lifecycle === 'delete' ? (
        <DeleteDomainDialog
          app={domain.service_name}
          domain={domain.domain}
          open
          onOpenChange={closeLifecycle}
        />
      ) : null}
      {diagnoseOpen ? (
        <DomainDiagnoseDialog
          domain={domain.domain}
          onClose={() => {
            setDiagnoseOpen(false)
          }}
        />
      ) : null}
      {recordOpen ? (
        <DomainDnsRecordDialog
          appName={domainScope(domain)}
          domain={domain.domain}
          onClose={() => {
            setRecordOpen(false)
          }}
        />
      ) : null}
    </>
  )
}
