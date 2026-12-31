import { useEffect, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { activeClient } from '../../lib/cliCommand'
import { hubStepUpMessage, useHubStepUp } from '../../hooks/useHubStepUp'
import { fixHttpsCommand } from '../../lib/certHub'
import { useAbilities } from '../../hooks/useAbilities'
import { detectDnsProvider } from '../../queries/domainDns'
import { DnsConnectPopover } from '../dns/DnsConnectPopover'
import { providerLabel } from '../dns/dnsSetup'
import {
  httpsCheckQueryOptions,
  useRunHttpsFix,
  type HttpsFinding,
} from '../../queries/httpsCheck'
import { BrandIcon } from '../BrandIcon'
import { CloudFirewallFix } from '../domains/CloudFirewallFix'
import { CommandBlock } from '../ui/code-block'
import { OwnCertUploadDialog } from './OwnCertUploadDialog'

const SEVERITY = {
  ok: { icon: CircleCheckGlassIcon, className: 'text-tone-success' },
  warn: { icon: CircleAlertGlassIcon, className: 'text-tone-warning' },
  error: { icon: CircleXGlassIcon, className: 'text-tone-danger' },
}

// Only facts in the finding's own text pick a logo.
function brandOf(f: HttpsFinding): 'cloudflare' | 'letsencrypt' | null {
  const text = `${f.title} ${f.message} ${f.fix?.label ?? ''}`
  if (/cloudflare/i.test(text)) return 'cloudflare'
  if (/let'?s encrypt|letsencrypt/i.test(text)) return 'letsencrypt'
  return null
}

const DNS_FIX_IDS = ['fix_dns_record_hint', 'add_caa_record_hint']
const PORT_FINDING_IDS = ['port80', 'port443']

// A hand-entered record turns into a button once the DNS account is connected.
function ConnectDnsToFix({
  domain,
  onConnected,
}: {
  domain: string
  onConnected: () => void
}) {
  const { t } = useTranslation('dnsSetup')
  const { can } = useAbilities()
  // Same key as the DNS wizard, so connecting an account refetches it.
  const det = useQuery({
    queryKey: ['dns-setup', 'detect', domain],
    queryFn: ({ signal }) => detectDnsProvider(domain, signal),
    enabled: can('root'),
    staleTime: 60_000,
    retry: false,
  }).data
  const wasOff = useRef(false)
  useEffect(() => {
    if (!det) return
    if (det.connected && wasOff.current) onConnected()
    wasOff.current = !det.connected
  }, [det, onConnected])
  if (det?.provider !== 'cloudflare' || det.connected) return null
  const label = providerLabel(det.provider)
  return (
    <DnsConnectPopover provider={det.provider} label={label} size="xs">
      {t('connectAction', { provider: label })}
    </DnsConnectPopover>
  )
}

// A blocked port has a way around it that needs no firewall change.
function TunnelInstead() {
  const { t } = useTranslation('https')
  return (
    <Button
      size="sm"
      variant="outline"
      nativeButton={false}
      render={<Link to="/settings/cloudflare-tunnel" />}
    >
      <BrandIcon name="cloudflare" className="size-4" />
      {t('httpsFix.useTunnel')}
    </Button>
  )
}

function Finding({
  domain,
  finding,
  onApplied,
}: {
  domain: string
  finding: HttpsFinding
  onApplied: () => void
}) {
  const { t } = useTranslation('https')
  const { t: tHub } = useTranslation('cloudflareHub')
  const run = useRunHttpsFix()
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, tHub)),
  )
  const [uploadOpen, setUploadOpen] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const { icon: Icon, className } = SEVERITY[finding.severity]
  const brand = brandOf(finding)
  const fix = finding.fix
  // The library upload needs files, so it opens the form instead of posting.
  const upload = fix?.id === 'use_own_certificate'
  const apply = () => {
    if (!fix?.api) return
    const { api, body } = fix
    setError('')
    void stepUp.run(async () => {
      await run.mutateAsync({ api, body })
      setConfirmOpen(false)
      onApplied()
    })
  }
  return (
    <li className="space-y-1.5 py-2">
      <div className="flex items-start gap-2">
        <Icon
          size="1.2em"
          aria-hidden="true"
          className={`mt-0.5 shrink-0 ${className}`}
        />
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-1.5 text-sm font-medium">
            {brand ? <BrandIcon name={brand} className="size-4" /> : null}
            <span>{finding.title}</span>
            <span className="sr-only">
              {t(`httpsFix.severity.${finding.severity}`)}
            </span>
          </p>
          <p className="text-xs break-words text-muted-foreground">
            {finding.message}
          </p>
        </div>
        {fix && (fix.api || upload) ? (
          <Button
            size="sm"
            variant="outline"
            writeAction
            disabled={run.isPending}
            onClick={() => {
              if (upload) setUploadOpen(true)
              // A request with a body writes settings, so it is shown first.
              else if (fix.body) setConfirmOpen(true)
              else apply()
            }}
          >
            <WrenchGlassIcon size="1.2em" aria-hidden="true" />
            {fix.label}
          </Button>
        ) : null}
      </div>
      {fix && !fix.api && !upload ? (
        <div className="space-y-1 pl-6">
          <p className="text-xs font-medium">{fix.label}</p>
          {fix.record ? (
            <CommandBlock
              code={fix.record}
              prompt={false}
              wrap
              className="p-1.5 text-xs"
            />
          ) : null}
          {fix.cli ? (
            <CommandBlock code={fix.cli} wrap className="p-1.5 text-xs" />
          ) : null}
          {DNS_FIX_IDS.includes(fix.id) ? (
            <ConnectDnsToFix domain={domain} onConnected={onApplied} />
          ) : null}
        </div>
      ) : null}
      {PORT_FINDING_IDS.includes(finding.id) && finding.severity === 'error' ? (
        <div className="pl-6">
          <TunnelInstead />
        </div>
      ) : null}
      {error && !confirmOpen ? (
        <p role="alert" className="pl-6 text-xs text-tone-danger">
          {error}
        </p>
      ) : run.isSuccess ? (
        <p role="status" className="pl-6 text-xs text-tone-success">
          {t('httpsFix.applied')}
        </p>
      ) : null}
      {fix?.api && fix.body ? (
        <ConfirmDialog
          open={confirmOpen}
          onOpenChange={setConfirmOpen}
          title={fix.label}
          description={
            fix.zone
              ? t('httpsFix.wholeZone', { zone: fix.zone })
              : fix.replaces
                ? t('httpsFix.replaces', { values: fix.replaces })
                : t('httpsFix.willWrite')
          }
          confirmLabel={t('httpsFix.apply')}
          pending={run.isPending}
          error={error || null}
          onConfirm={apply}
        >
          {fix.hosts?.length ? (
            <ul className="max-h-40 overflow-y-auto font-mono text-xs break-all">
              {fix.hosts.map((h) => (
                <li key={h}>{h}</li>
              ))}
            </ul>
          ) : null}
          <CommandBlock
            code={fix.record ?? JSON.stringify(fix.body)}
            prompt={false}
            wrap
            className="p-1.5 text-xs"
          />
          {stepUp.dialog}
        </ConfirmDialog>
      ) : (
        stepUp.dialog
      )}
      {upload ? (
        <OwnCertUploadDialog
          open={uploadOpen}
          target={null}
          onOpenChange={(next) => {
            setUploadOpen(next)
            if (!next) onApplied()
          }}
        />
      ) : null}
    </li>
  )
}

/** On demand check of every common cause of broken HTTPS, with fixes in place. */
export function HttpsFixCheck({ domain }: { domain: string }) {
  const { t } = useTranslation('https')
  const [asked, setAsked] = useState(false)
  const { can } = useAbilities()
  const check = useQuery({
    ...httpsCheckQueryOptions(domain),
    enabled: asked,
  })
  const findings = check.data?.findings ?? []
  const problems = findings.filter((f) => f.severity !== 'ok')
  const passed = findings.length - problems.length
  const refetch = () => {
    void check.refetch()
  }
  return (
    <section aria-label={t('httpsFix.title')} className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={check.isFetching}
          onClick={() => {
            if (asked) refetch()
            else setAsked(true)
          }}
        >
          <WrenchGlassIcon size="1.2em" aria-hidden="true" />
          {check.isFetching ? t('httpsFix.checking') : t('httpsFix.title')}
        </Button>
        <p className="text-xs text-muted-foreground" aria-live="polite">
          {check.data
            ? t('httpsFix.summary', { count: problems.length, passed })
            : null}
        </p>
      </div>
      {check.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {check.error.message}
        </p>
      ) : null}
      {problems.length > 0 ? (
        <ul className="max-h-80 divide-y divide-border overflow-y-auto">
          {problems.map((f) => (
            <Finding
              key={f.id}
              domain={domain}
              finding={f}
              onApplied={refetch}
            />
          ))}
        </ul>
      ) : null}
      {can('root') &&
      problems.some(
        (f) => PORT_FINDING_IDS.includes(f.id) && f.severity === 'error',
      ) ? (
        <CloudFirewallFix domain={domain} onApplied={refetch} />
      ) : null}
      {asked ? (
        <CommandBlock
          code={fixHttpsCommand(activeClient(), domain)}
          wrap
          className="p-1.5 text-xs"
        />
      ) : null}
    </section>
  )
}

// ref: 11623dd2a363
