import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { hubStepUpMessage, useHubStepUp } from '../../hooks/useHubStepUp'
import { proxyCertTrusted } from '../../lib/dnsPill'
import { findProxyDomain } from '../../lib/proxyIntegration'
import { wizardRecords, type DomainKind } from '../../lib/domainWizard'
import { useStoredCertTrusted } from '../../queries/certificates'
import { useDomainCheck } from '../../queries/domainCheck'
import { useRunGoLive } from '../../queries/goLive'
import { useServerAddress } from '../../queries/serverAddress'
import {
  isPlanChanged,
  tunnelPublishKeys,
  usePublishPreview,
  usePublishTunnel,
  type PublishResult,
} from '../../queries/tunnelPublish'
import { proxyIntegrationQueryOptions } from '../../queries/proxyIntegration'
import { DomainReadinessSteps } from './DomainReadinessSteps'
import { DomainWwwCard } from './DomainWwwCard'
import { allStepsDone, readinessSteps } from './domainReadiness'
import { useDomainUrl } from '../overview/useAppUrl'

function CopyRow({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('domains')
  const { copied, copy } = useCopyToClipboard()
  return (
    <div className="flex items-center gap-2 rounded-md border border-input bg-background p-1.5">
      <span className="w-12 shrink-0 text-xs font-medium text-muted-foreground">
        {label}
      </span>
      <code className="min-w-0 flex-1 text-xs break-all">{value}</code>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={
          copied
            ? t('addWizard.step2.copied', { label })
            : t('addWizard.step2.copy', { label })
        }
        onClick={() => {
          copy(value)
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-5" aria-hidden="true" />
        ) : (
          <CopyGlassIcon className="size-5" aria-hidden="true" />
        )}
      </Button>
    </div>
  )
}

function TunnelRoute({
  app,
  domain,
  plan,
  onDone,
}: {
  app: string
  domain: string
  plan: PublishResult
  onDone: () => void
}) {
  const { t } = useTranslation('domainAttach')
  const { t: tHub } = useTranslation('cloudflareHub')
  const qc = useQueryClient()
  const publish = usePublishTunnel()
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) => {
    setError(isPlanChanged(e) ? t('route.changed') : hubStepUpMessage(e, tHub))
    // Show what is there now before the next try.
    void qc.invalidateQueries({ queryKey: tunnelPublishKeys.advice(app) })
  })
  const needs = plan.needs_confirm ?? []
  const replaced = plan.changes.filter(
    (c) => c.action === 'replace' && c.detail,
  )

  return (
    <div className="space-y-2">
      {needs.length > 0 ? (
        <div className="space-y-1 text-xs">
          <p className="text-tone-warning">{t('route.warn')}</p>
          {replaced.map((c) => (
            <p key={c.id} className="font-mono break-all text-muted-foreground">
              {t('route.old')} {c.detail}
            </p>
          ))}
        </div>
      ) : null}
      {error ? (
        <p className="text-sm text-tone-danger" role="alert">
          {error}
        </p>
      ) : null}
      <Button
        type="button"
        disabled={publish.isPending}
        onClick={() => {
          setError('')
          void stepUp.run(async () => {
            await publish.mutateAsync({
              app_id: app,
              hostname: domain,
              dry_run: false,
              overwrite: needs.some((n) => n !== 'connector'),
              replace_connector: needs.includes('connector'),
              plan_hash: plan.plan_hash,
            })
            onDone()
          })
        }}
      >
        {publish.isPending
          ? t('route.publishing')
          : t(needs.length > 0 ? 'route.replace' : 'route.publish')}
      </Button>
      {stepUp.dialog}
    </div>
  )
}

// Step 2: the picked route (tunnel, or the exact records), plus a one click apply only when a provider is connected.
export function PointStep({
  app,
  domain,
  kind,
  onContinue,
  onBack,
}: {
  app: string
  domain: string
  kind: DomainKind
  onContinue: () => void
  onBack: () => void
}) {
  const { t } = useTranslation('domains')
  const check = useDomainCheck(app, domain, { poll: false })
  const goLive = useRunGoLive(app, domain)
  const data = check.data
  const { t: tRoute } = useTranslation('domainAttach')
  const address = useServerAddress()
  const behindNat = address.data?.behind_nat === true
  const preview = usePublishPreview(app, domain, useCloudflareConnected())
  const plan = preview.data?.manual === false ? preview.data : undefined
  const [choice, setChoice] = useState<'tunnel' | 'records' | null>(null)
  const auto =
    plan?.advice.recommended === 'tunnel' ? 'tunnel' : ('records' as const)
  const tunnelPlan = (choice ?? auto) === 'tunnel' ? plan : undefined
  const why = tunnelPlan
    ? 'route.tunnel'
    : data?.challenge === 'dns-01-required'
      ? 'route.dns'
      : behindNat
        ? 'route.forward'
        : 'route.direct'
  const deciding = address.isLoading || preview.isLoading
  const rows = wizardRecords(
    domain,
    kind,
    data?.expected_host,
    data?.expected_ipv4?.[0],
    data?.expected_ipv6?.[0],
  )
  const hasProvider = Boolean(
    data?.dns_provider && data.dns_provider !== 'none',
  )
  const applied = goLive.isSuccess
  const applyFirst = hasProvider && !applied

  return (
    <div className="space-y-3">
      {deciding ? null : (
        <p className="text-sm font-medium" aria-live="polite">
          {tRoute(why)}
        </p>
      )}
      {tunnelPlan ? null : (
        <p className="text-sm text-muted-foreground">
          {t('addWizard.step2.intro', { domain })}
        </p>
      )}
      {tunnelPlan ? null : check.isPending || deciding ? (
        <p className="text-sm text-muted-foreground" aria-live="polite">
          {t('addWizard.step2.loading')}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-tone-danger" role="alert">
          {t('addWizard.step2.noRecords')}
        </p>
      ) : (
        <div className="space-y-2">
          {rows.map((r) => (
            <div key={r.type} className="space-y-1">
              <CopyRow label={t('addWizard.step2.type')} value={r.type} />
              <CopyRow label={t('addWizard.step2.name')} value={r.name} />
              <CopyRow label={t('addWizard.step2.value')} value={r.value} />
            </div>
          ))}
        </div>
      )}
      {tunnelPlan ? (
        <TunnelRoute
          app={app}
          domain={domain}
          plan={tunnelPlan}
          onDone={onContinue}
        />
      ) : (
        <p className="text-sm" aria-live="polite">
          {goLive.isSuccess
            ? t('addWizard.step2.applied')
            : hasProvider
              ? t('addWizard.step2.providerOn')
              : t('addWizard.step2.providerOff')}
        </p>
      )}
      {plan ? (
        <Button
          type="button"
          variant="link"
          size="sm"
          onClick={() => {
            setChoice(tunnelPlan ? 'records' : 'tunnel')
          }}
        >
          {tRoute(tunnelPlan ? 'route.useRecords' : 'route.useTunnel')}
        </Button>
      ) : null}
      {goLive.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {t('addWizard.step2.applyFailed', { message: goLive.error.message })}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t('addWizard.back')}
        </Button>
        {tunnelPlan ? null : applyFirst ? (
          <Button
            type="button"
            disabled={goLive.isPending}
            onClick={() => {
              goLive.mutate({})
            }}
          >
            {goLive.isPending
              ? t('addWizard.step2.applying')
              : t('addWizard.step2.apply')}
          </Button>
        ) : (
          <Button type="button" onClick={onContinue}>
            {t('addWizard.step2.continue')}
          </Button>
        )}
      </div>
      {applyFirst && !tunnelPlan ? (
        <Button type="button" variant="link" size="sm" onClick={onContinue}>
          {t('addWizard.step2.continue')}
        </Button>
      ) : null}
    </div>
  )
}

// Step 3: live readiness with its countdown; success only once every step is done.
export function LiveStep({
  app,
  domain,
  kind,
  onBack,
  onAddAnother,
  onFinishLater,
}: {
  app: string
  domain: string
  kind: DomainKind
  onBack: () => void
  onAddAnother: () => void
  onFinishLater: () => void
}) {
  const { t } = useTranslation('domains')
  const check = useDomainCheck(app, domain, { poll: false })
  const proxy = useQuery(proxyIntegrationQueryOptions())
  const data = check.data
  const toUrl = useDomainUrl()
  const proxyRow = findProxyDomain(proxy.data, domain)
  const storedTrusted = useStoredCertTrusted(domain, data?.tls_owner)
  const input = data
    ? {
        status: data.status,
        verdict: data.verdict,
        tlsOwner: data.tls_owner,
        hasAcmeFailure: Boolean(data.acme_failure),
        certTrusted:
          proxyCertTrusted(proxyRow, data.proxy_certificate) ||
          (!proxyRow && storedTrusted),
        proxyCertificate: data.proxy_certificate,
        proxyRow,
        route: data.route,
      }
    : null
  const done = input ? allStepsDone(readinessSteps(input)) : false

  if (done) {
    return (
      <div className="space-y-3">
        <div aria-live="polite">
          <p className="font-medium text-tone-success">
            {t('addWizard.step3.doneTitle', { domain })}
          </p>
          <p className="text-sm text-muted-foreground">
            {t('addWizard.step3.doneBody')}
          </p>
        </div>
        {kind === 'apex' ? (
          <DomainWwwCard appName={app} domain={domain} />
        ) : null}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Button type="button" variant="outline" onClick={onAddAnother}>
            {t('addWizard.step3.addAnother')}
          </Button>
          <Button
            render={<a href={toUrl(domain)} target="_blank" rel="noreferrer" />}
            nativeButton={false}
          >
            {t('addWizard.step3.open', { domain })}
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        {t('addWizard.step3.waiting')}
      </p>
      {input ? (
        <DomainReadinessSteps
          domain={domain}
          proxyRow={proxyRow}
          authoritative={data?.authoritative}
          localStale={data?.local_stale}
          checkedAt={data?.checked_at}
          isFetching={check.isFetching}
          onRefetch={() => {
            void check.refetch()
          }}
          input={input}
        />
      ) : null}
      {kind === 'apex' ? (
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('addWizard.step3.wwwTitle')}</p>
          <p className="text-xs text-muted-foreground">
            {t('addWizard.step3.wwwBody', { domain })}
          </p>
          <DomainWwwCard appName={app} domain={domain} />
        </div>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t('addWizard.back')}
        </Button>
        <Button type="button" variant="outline" onClick={onFinishLater}>
          {t('addWizard.step3.finishLater')}
        </Button>
      </div>
    </div>
  )
}
