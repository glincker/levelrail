import { LoadError } from '@/components/LoadError'
import { useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import { domainCheckKeys } from '../../queries/domainCheck'
import { domainDetailKeys } from '../../queries/domainDetail'
import {
  applyDnsRecord,
  domainDnsFixKeys,
  planDnsFix,
} from '../../queries/domainDnsFix'
import {
  isPlanChanged,
  isPublishRefused,
  usePublishPreview,
  usePublishTunnel,
} from '../../queries/tunnelPublish'
import { useBoundedRecheck } from './useBoundedRecheck'
import { detectDnsProvider } from '../../queries/domainDns'
import { DnsConnectPopover } from './DnsConnectPopover'
import { providerLabel } from './dnsSetup'
import { NO_DNS_PROVIDER, useDnsFixAvailable } from './useDnsFixAvailable'

interface Props {
  app: string
  domain: string
  /** Re-reads the caller's own status after the write and on each recheck. */
  onFixed?: () => void
  /** Shown when there is nothing to create here. */
  fallback?: ReactNode
}

/** One button that writes this domain's record or publishes it through the tunnel. */
export function DomainDnsFix({
  app,
  domain,
  onFixed,
  fallback = null,
}: Readonly<Props>) {
  const { t } = useTranslation('dnsSetup')
  const qc = useQueryClient()
  const available = useDnsFixAvailable(app, domain)
  const planQ = useQuery({
    queryKey: domainDnsFixKeys.plan(app, domain),
    queryFn: () => planDnsFix(app, domain),
    enabled: available,
    retry: false,
  })
  const det = useQuery({
    queryKey: ['dns-setup', 'detect', domain],
    queryFn: () => detectDnsProvider(domain),
    enabled: available,
    staleTime: 60_000,
    retry: false,
  }).data
  // The plan drops publish errors, so the refusal and target come from here.
  const preview = usePublishPreview(app, domain, available)
  const publish = usePublishTunnel()
  const [confirming, setConfirming] = useState(false)
  const [done, setDone] = useState(false)
  const [error, setError] = useState('')
  const fail = (e: unknown) => {
    if (!isPlanChanged(e)) {
      setError(e instanceof Error ? e.message : '')
      return
    }
    // Show the current plan and ask again before anything is replaced.
    setConfirming(false)
    setError(t('fix.changed'))
    void qc.invalidateQueries({
      queryKey: domainDnsFixKeys.plan(app, domain),
    })
  }
  const stepUp = useHubStepUp('cloudflare', fail)

  const refresh = async () => {
    onFixed?.()
    await Promise.all(
      [
        domainCheckKeys.detail(app, domain),
        domainDetailKeys.one(domain),
        ['dns-setup'],
      ].map((queryKey) => qc.invalidateQueries({ queryKey })),
    )
  }
  const recheck = useBoundedRecheck({ active: done, done: false, run: refresh })
  const written = () => {
    setDone(true)
    void refresh()
  }
  const record = useMutation({
    meta: { errorToast: false },
    mutationFn: (p: { replace: boolean; hash?: string }) =>
      applyDnsRecord(app, domain, p.replace, p.hash),
    onSuccess: written,
    onError: fail,
  })

  const plan = planQ.data
  if (!available) return <>{fallback}</>
  if (done) {
    return (
      <div className="flex flex-wrap items-center justify-end gap-2">
        {recheck.exhausted ? null : (
          <span
            aria-hidden="true"
            className="size-2 shrink-0 animate-pulse rounded-full bg-muted-foreground motion-reduce:animate-none"
          />
        )}
        <p role="status" className="text-sm text-muted-foreground">
          {t(recheck.exhausted ? 'fix.slow' : 'fix.done')}
        </p>
        <Button
          type="button"
          variant="outline"
          size="xs"
          onClick={() => {
            recheck.restart()
            void refresh()
          }}
        >
          {t('fix.checkNow')}
        </Button>
      </div>
    )
  }
  if (planQ.isLoading || preview.isLoading) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('loading')}
      </p>
    )
  }
  if (isPublishRefused(preview.error)) {
    return (
      <p role="alert" className="text-sm text-tone-warning">
        {t('fix.refused', { reason: preview.error.message })}
      </p>
    )
  }
  if (!plan || plan.method === 'none' || plan.method === 'exists') {
    const why = planQ.error?.message ?? plan?.message
    if (det && NO_DNS_PROVIDER.test(why ?? '')) {
      const label = providerLabel(det.provider)
      return (
        <div className="space-y-2">
          <p className="text-sm text-muted-foreground">{t('fix.noProvider')}</p>
          <DnsConnectPopover provider={det.provider} label={label}>
            {t('connectAction', { provider: label })}
          </DnsConnectPopover>
        </div>
      )
    }
    return (
      <div className="space-y-2">
        {planQ.isError ? (
          <LoadError error={planQ.error} onRetry={() => void planQ.refetch()} />
        ) : (
          <p className="text-sm text-muted-foreground">
            {plan?.method === 'exists' ? t('fix.exists') : why}
          </p>
        )}
        {fallback}
      </div>
    )
  }

  const replaces = plan.old.length > 0 || plan.replaceConnector
  const run = () => {
    if (replaces && !confirming) {
      setConfirming(true)
      return
    }
    setError('')
    if (plan.method === 'record') {
      record.mutate({ replace: replaces, hash: plan.planHash })
      return
    }
    void stepUp.run(async () => {
      await publish.mutateAsync({
        app_id: app,
        hostname: domain,
        dry_run: false,
        overwrite: plan.old.length > 0,
        replace_connector: plan.replaceConnector,
        plan_hash: plan.planHash,
      })
      written()
    })
  }
  const busy = record.isPending || publish.isPending

  return (
    <div className="space-y-2" data-testid="dns-fix">
      <ul className="space-y-0.5 font-mono text-xs break-all">
        {plan.old.map((o) => (
          <li key={o} className="text-muted-foreground line-through">
            {o}
          </li>
        ))}
        {plan.next.map((n) => (
          <li key={n}>{n}</li>
        ))}
      </ul>
      {plan.method === 'tunnel' && preview.data?.target ? (
        <p className="text-xs break-all text-muted-foreground">
          {t('fix.exposes', { target: preview.data.target })}
        </p>
      ) : null}
      {confirming ? (
        <p role="alert" className="text-xs text-tone-warning">
          {t(plan.replaceConnector ? 'fix.warnConnector' : 'fix.warn')}
        </p>
      ) : null}
      <Button type="button" disabled={busy} onClick={run}>
        {busy
          ? t('fix.working')
          : confirming
            ? t('fix.confirm')
            : t(
                replaces
                  ? 'fix.replace'
                  : plan.method === 'tunnel'
                    ? 'fix.publish'
                    : 'fix.create',
              )}
      </Button>
      {error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {error}
        </p>
      ) : null}
      {stepUp.dialog}
    </div>
  )
}

// ref: 3aa46cb8fa42
