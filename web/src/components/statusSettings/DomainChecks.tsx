import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { formatDateTime } from '@/lib/formatDate'
import { useBlockedUntil } from '../../hooks/useBlockedUntil'
import {
  retryAtOf,
  useRenewStatusCert,
  type StatusDomain,
  type StatusDomainCert,
  type StatusDomainDns,
} from '../../queries/statusPageDomain'
import {
  useSaveStatusPageSettings,
  type StatusPageSettings,
} from '../../queries/statusPage'
import { StatusPill } from '../kit/StatusPill'
import type { Tone } from '../kit/tone'
import { FixButton } from '../settingsKit/FixButton'
import { CopyRow } from './CopyRow'
import { DnsApply } from './DnsApply'
import { Gate } from './Gate'

function Step({
  title,
  tone,
  state,
  children,
}: {
  title: string
  tone: Tone
  state: string
  children?: ReactNode
}) {
  return (
    <li className="space-y-2 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-semibold text-foreground">{title}</h4>
        <StatusPill tone={tone} label={state} size="sm" />
      </div>
      {children}
    </li>
  )
}

const note = 'text-sm text-muted-foreground'

function RouteStep({
  d,
  settings,
  canWrite,
}: {
  d: StatusDomain
  settings: StatusPageSettings
  canWrite: boolean
}) {
  const { t } = useTranslation('statusPage')
  const save = useSaveStatusPageSettings()
  const state = d.route.state
  return (
    <Step
      title={t('domain.step.route')}
      tone={
        state === 'ok' ? 'success' : state === 'conflict' ? 'danger' : 'neutral'
      }
      state={t(`domain.route.${state}`)}
    >
      {state === 'conflict' ? (
        <>
          <p role="alert" className="text-sm text-destructive">
            {d.route.message}
          </p>
          <p className={note}>{t('domain.fix409')}</p>
        </>
      ) : null}
      {state === 'off' ? (
        <>
          <p className={note}>{t('domain.routeOffHint')}</p>
          <Gate reason={canWrite ? null : t('perm.write')}>
            {({ disabled, describedBy }) => (
              <Button
                type="button"
                size="sm"
                aria-describedby={describedBy}
                disabled={disabled || save.isPending}
                onClick={() => {
                  save.mutate({ ...settings, enabled: true })
                }}
              >
                {t('hero.publish')}
              </Button>
            )}
          </Gate>
          {save.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {save.error.message}
            </p>
          ) : null}
        </>
      ) : null}
    </Step>
  )
}

const DNS_TONE: Record<StatusDomainDns['status'], Tone> = {
  connected: 'success',
  propagating: 'info',
  resolves_elsewhere: 'warning',
  not_resolving: 'warning',
  unconfigured: 'warning',
}

function DnsStep({ dns, isRoot }: { dns: StatusDomainDns; isRoot: boolean }) {
  const { t } = useTranslation('statusPage')
  const needsRecord =
    dns.status === 'not_resolving' || dns.status === 'resolves_elsewhere'
  const record = dns.status === 'connected' ? undefined : dns.record
  return (
    <Step
      title={t('domain.step.dns')}
      tone={DNS_TONE[dns.status]}
      state={t(`domain.dns.${dns.status}`)}
    >
      <p className={note}>{t(`domain.dnsHint.${dns.status}`)}</p>
      {dns.message ? <p className={note}>{dns.message}</p> : null}
      {dns.resolved?.length ? (
        <p className="font-mono text-xs break-all text-muted-foreground">
          {t('domain.resolvesTo', { value: dns.resolved.join(', ') })}
        </p>
      ) : null}
      {dns.wildcard_covered ? (
        <p className="text-sm text-tone-success">
          {t('domain.wildcardDns', { name: dns.wildcard_name })}
        </p>
      ) : null}
      {dns.status === 'unconfigured' ? (
        <Link
          to="/settings/platform/addresses"
          className={buttonVariants({ size: 'sm' })}
        >
          {t('domain.setAddress')}
        </Link>
      ) : null}
      {record ? (
        <div className="space-y-1.5">
          <p className="text-xs font-medium text-foreground">
            {t('domain.addRecord')}
          </p>
          <CopyRow label={t('domain.record.type')} value={record.type} />
          <CopyRow label={t('domain.record.name')} value={record.name} />
          <CopyRow label={t('domain.record.value')} value={record.value} />
          <CopyRow
            label={t('domain.record.ttl')}
            value={String(record.ttl_seconds)}
          />
        </div>
      ) : null}
      {needsRecord && dns.provider ? (
        <DnsApply provider={dns.provider} isRoot={isRoot} />
      ) : null}
      {needsRecord && !dns.provider ? (
        <p className={note}>
          {t('domain.noProvider')}{' '}
          <Link
            to="/settings/platform/dns-providers"
            className="text-primary underline underline-offset-2"
          >
            {t('domain.connectProvider')}
          </Link>
        </p>
      ) : null}
    </Step>
  )
}

const CERT_TONE: Record<StatusDomainCert['state'], Tone> = {
  off: 'neutral',
  upstream: 'success',
  pending: 'info',
  issued: 'success',
  failed: 'danger',
}

function CertStep({
  cert,
  isRoot,
}: {
  cert: StatusDomainCert
  isRoot: boolean
}) {
  const { t } = useTranslation('statusPage')
  const renew = useRenewStatusCert()
  const safeAt = Math.max(
    cert.next_safe_at ? Date.parse(cert.next_safe_at) : 0,
    retryAtOf(renew.error),
  )
  const waiting = useBlockedUntil(safeAt)
  const waitUntil = waiting
    ? formatDateTime(new Date(safeAt).toISOString())
    : null
  const blocked = !isRoot
    ? t('perm.root')
    : waitUntil
      ? t('domain.cert.wait', { when: waitUntil })
      : null
  const days = cert.days_left
  return (
    <Step
      title={t('domain.step.cert')}
      tone={CERT_TONE[cert.state]}
      state={
        cert.state === 'issued' && days !== undefined
          ? t('domain.cert.daysLeft', { n: days })
          : t(`domain.cert.state.${cert.state}`)
      }
    >
      <p className={note}>{t(`domain.cert.hint.${cert.state}`)}</p>
      {cert.state === 'issued' && cert.not_after ? (
        <p className={note}>
          {t('domain.cert.validUntil', {
            when: formatDateTime(cert.not_after),
            issuer: cert.issuer || t('domain.cert.unknownIssuer'),
          })}
        </p>
      ) : null}
      {cert.error ? (
        <p role="alert" className="text-sm break-words text-destructive">
          {cert.error}
        </p>
      ) : null}
      {cert.explanation ? <p className={note}>{cert.explanation}</p> : null}
      {cert.hint ? <p className={note}>{cert.hint}</p> : null}
      {cert.wildcard ? <p className={note}>{cert.wildcard.note}</p> : null}
      {cert.uploaded ? (
        <p className={note}>{t('domain.cert.uploaded')}</p>
      ) : null}
      {cert.state === 'off' ? (
        <Link
          to="/settings/platform/https"
          className={buttonVariants({ size: 'sm' })}
        >
          {t('domain.cert.turnOn')}
        </Link>
      ) : null}
      {cert.renewable && cert.state === 'failed' ? (
        blocked ? (
          <Gate reason={blocked}>
            {({ describedBy }) => (
              <Button
                type="button"
                size="sm"
                disabled
                aria-describedby={describedBy}
              >
                {t('domain.cert.retry')}
              </Button>
            )}
          </Gate>
        ) : (
          <FixButton
            primary
            active
            label={t('domain.cert.retry')}
            effect={t('domain.cert.retryEffect')}
            onFix={() => renew.mutateAsync()}
          />
        )
      ) : null}
      {cert.renewable && cert.state === 'issued' ? (
        <Gate reason={blocked}>
          {({ disabled, describedBy }) => (
            <ConfirmAction
              trigger={(open) => (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={disabled || renew.isPending}
                  aria-describedby={describedBy}
                  onClick={open}
                >
                  {t('domain.cert.renew')}
                </Button>
              )}
              title={t('domain.cert.renewTitle')}
              consequences={[t('domain.cert.renewWarn')]}
              confirmLabel={t('domain.cert.renew')}
              onConfirm={(close) => {
                close()
                renew.mutate()
              }}
            />
          )}
        </Gate>
      ) : null}
      {renew.isSuccess ? (
        <p role="status" className={note}>
          {t('domain.cert.requested')}
        </p>
      ) : null}
      {renew.isError && (cert.state !== 'failed' || waiting) ? (
        <p role="alert" className="text-sm text-destructive">
          {renew.error.message}
        </p>
      ) : null}
    </Step>
  )
}

export function DomainChecks({
  d,
  settings,
  canWrite,
  isRoot,
}: {
  d: StatusDomain
  settings: StatusPageSettings
  canWrite: boolean
  isRoot: boolean
}) {
  const { t } = useTranslation('statusPage')
  const http = d.http
  return (
    <ol className="divide-y divide-border rounded-lg border border-border bg-card">
      <RouteStep d={d} settings={settings} canWrite={canWrite} />
      {d.route.state !== 'conflict' && d.dns ? (
        <DnsStep dns={d.dns} isRoot={isRoot} />
      ) : null}
      {d.route.state !== 'conflict' && d.certificate ? (
        <CertStep cert={d.certificate} isRoot={isRoot} />
      ) : null}
      {d.route.state === 'ok' && http ? (
        <Step
          title={t('domain.step.http')}
          tone={
            http.state === 'ok'
              ? 'success'
              : http.state === 'failed'
                ? 'warning'
                : 'neutral'
          }
          state={t(`domain.http.${http.state}`)}
        >
          {http.message ? (
            <p className={note}>
              {http.message}
              {http.status_code ? ` (HTTP ${http.status_code})` : ''}
            </p>
          ) : null}
          {http.state === 'ok' && d.url ? (
            <a
              href={d.url}
              target="_blank"
              rel="noopener noreferrer"
              className={buttonVariants({ size: 'sm' })}
            >
              {t('hero.open')}
              <ExternalLinkGlassIcon size="1.2em" aria-hidden="true" />
            </a>
          ) : null}
        </Step>
      ) : null}
    </ol>
  )
}

// ref: 1698f186afef
