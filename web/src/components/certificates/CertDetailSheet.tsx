import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { formatDateTime } from '@/lib/formatDate'
import { ValidityBar } from '../brand/CertBadges'
import { certLifecycle } from '../brand/certLifecycle'
import { CliHints } from '../cli/CliHints'
import { LazyCloudflareBadge } from '../cloudflareSource/lazy'
import { DomainTLSCertControl } from '../DomainTLSCertControl'
import { RenewCertificateButton } from '../RenewCertificateButton'
import { activeClient } from '../../lib/cliCommand'
import { isInternalCert, isProxyManagedCert } from '../../lib/certStatus'
import type { CertificateCenterRow } from '../../lib/certificateCenter'
import { certBadgesFor, certDetailCommands } from '../../lib/certHub'
import type { CertExportSource } from '../../queries/certExport'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import {
  libraryCertForHost,
  ownCertsQueryOptions,
} from '../../queries/tlsLibrary'
import { AcmeFailureSummary } from './AcmeFailureSummary'
import { CertHubBadges, IssuerLogo } from './CertHubBadges'
import { CertExportDialog } from './CertExportDialog'
import { HttpsFixCheck } from './HttpsFixCheck'
import { ServedHostRow } from './ServedCheck'
import { TruncatedText } from '@/components/ui/TruncatedText'

function when(iso?: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : formatDateTime(d)
}

function Fact({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words text-foreground">{children}</dd>
    </>
  )
}

function DetailBody({ row }: { row: CertificateCenterRow }) {
  const { t } = useTranslation('https')
  const { t: tExport } = useTranslation('certExport')
  const [ownOpen, setOwnOpen] = useState(false)
  const [exportOpen, setExportOpen] = useState(false)
  const channels = useNotificationChannelsOptional()
  const { cert, appName, domain } = row
  const library = libraryCertForHost(
    useQuery(ownCertsQueryOptions()).data?.items,
    domain,
  )
  const internal = cert ? isInternalCert(cert) : false
  const proxy = cert ? isProxyManagedCert(cert) : row.tlsOwner === 'proxy'
  const canRenew =
    Boolean(appName) && !proxy && (!cert || cert.source === 'acme')
  const failure = cert?.acme_failure ?? row.acmeFailure
  const apps = cert?.apps?.length ? cert.apps : appName ? [appName] : []
  const sans = cert?.sans?.length ? cert.sans : [domain]
  const channelCount = channels.data?.length
  const exportSource: CertExportSource | null = library
    ? { kind: 'library', id: library.id }
    : proxy || !cert
      ? null
      : cert.source === 'custom' && appName
        ? { kind: 'domain', app: appName, host: domain }
        : cert.source === 'acme'
          ? { kind: 'acme', host: domain }
          : null

  return (
    <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-4 pb-4 text-sm">
      <CertHubBadges badges={certBadgesFor(row)} />
      {failure ? (
        <AcmeFailureSummary
          failure={failure}
          appName={appName}
          domain={domain}
          canRetry={canRenew}
        />
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {canRenew && appName && !failure ? (
          <RenewCertificateButton appName={appName} domain={domain} />
        ) : null}
        {library ? (
          <Link
            to="/domains/certificates"
            search={{ view: 'library' }}
            className="text-xs underline"
          >
            {t('certHub.detail.libraryServed', { name: library.name })}
          </Link>
        ) : null}
        {appName && !proxy && !library ? (
          <Button
            size="sm"
            variant="outline"
            aria-expanded={ownOpen}
            onClick={() => {
              setOwnOpen((o) => !o)
            }}
          >
            {t('certTable.useOwn')}
          </Button>
        ) : null}
        {exportSource ? (
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setExportOpen(true)
            }}
          >
            <DownloadGlassIcon className="size-4" />
            {tExport('button')}
          </Button>
        ) : null}
        {proxy ? (
          <Link to="/network/proxy" className="text-xs underline">
            {t('certTable.proxyLink')}
          </Link>
        ) : null}
      </div>
      {exportSource ? (
        <CertExportDialog
          open={exportOpen}
          onOpenChange={setExportOpen}
          source={exportSource}
          label={library?.name ?? domain}
        />
      ) : null}
      {ownOpen && appName && !library ? (
        <DomainTLSCertControl
          appName={appName}
          domain={domain}
          autoIssued={Boolean(cert) && !proxy}
        />
      ) : null}

      {appName ? <HttpsFixCheck key={domain} domain={domain} /> : null}

      <ServedHostRow domain={domain} />

      <section aria-label={t('certHub.detail.facts')} className="space-y-2">
        <dl className="grid grid-cols-[7rem_1fr] gap-x-3 gap-y-1.5 text-xs">
          <Fact label={t('certHub.detail.issuer')}>
            <IssuerLogo issuer={cert?.issuer} kind={cert?.kind} withName />
          </Fact>
          <Fact label={t('certHub.detail.source')}>
            {cert
              ? t(`certHub.source.${cert.source}`)
              : t('certHub.detail.notIssued')}
          </Fact>
          <Fact label={t('certHub.detail.validFrom')}>
            {when(cert?.not_before)}
          </Fact>
          <Fact label={t('certHub.detail.validTo')}>
            {internal ? t('certHub.autoRenewed') : when(cert?.not_after)}
          </Fact>
          {cert?.last_renewal ? (
            <Fact label={t('certHub.detail.lastRenewal')}>
              {when(cert.last_renewal.at)} (
              {t(`certHub.renewal.${cert.last_renewal.result}`)})
            </Fact>
          ) : null}
          {cert?.next_retry_at ? (
            <Fact label={t('certHub.detail.nextRetry')}>
              {when(cert.next_retry_at)}
            </Fact>
          ) : null}
          {cert?.ocsp_status ? (
            <Fact label={t('certHub.detail.ocsp')}>
              {t(`certHub.ocsp.${cert.ocsp_status}`)}
            </Fact>
          ) : null}
        </dl>
        {cert && !internal && cert.not_after ? (
          <ValidityBar
            notBefore={cert.not_before}
            notAfter={cert.not_after}
            state={certLifecycle(cert.status, cert.not_after, 0).state}
          />
        ) : null}
      </section>

      <section aria-label={t('certHub.detail.names')} className="space-y-1.5">
        <h3 className="text-xs font-semibold text-foreground">
          {t('certHub.detail.namesCount', { count: sans.length })}
        </h3>
        <ul className="flex max-h-28 flex-wrap gap-1 overflow-y-auto">
          {sans.map((n) => (
            <li
              key={n}
              className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs"
            >
              {n}
            </li>
          ))}
        </ul>
      </section>

      <section
        aria-label={t('certHub.detail.connected')}
        className="space-y-1.5"
      >
        <h3 className="text-xs font-semibold text-foreground">
          {t('certHub.detail.connected')}
        </h3>
        <ul className="divide-y divide-border rounded-md border border-border text-xs">
          {apps.map((a) => (
            <li
              key={a}
              className="flex items-center justify-between gap-2 px-3 py-1.5"
            >
              <span>{t('certHub.detail.app', { name: a })}</span>
              <Link
                to="/apps/$name/domains/$domain"
                params={{ name: a, domain }}
                className="text-primary underline-offset-4 hover:underline"
              >
                {t('certHub.detail.openDomain')}
              </Link>
            </li>
          ))}
          {apps.length === 0 ? (
            <li className="px-3 py-1.5 text-muted-foreground">
              {t('certHub.detail.noApps')}
            </li>
          ) : null}
          {row.origin ? (
            <li className="flex items-center justify-between gap-2 px-3 py-1.5">
              <span>{t('certHub.detail.dnsSource')}</span>
              <LazyCloudflareBadge row={row.origin} withHubLink />
            </li>
          ) : null}
          <li className="flex items-center justify-between gap-2 px-3 py-1.5">
            <span>
              {channelCount === undefined
                ? t('certHub.detail.alerts')
                : t('certHub.detail.alertsCount', { count: channelCount })}
            </span>
            <Link
              to="/settings/notification-channels"
              className="text-primary underline-offset-4 hover:underline"
            >
              {t('certHub.detail.manageAlerts')}
            </Link>
          </li>
        </ul>
      </section>

      {appName ? (
        <div className="flex items-center justify-end gap-2 text-xs text-muted-foreground">
          <span aria-hidden="true">{t('certHub.cli.title')}</span>
          <CliHints
            title={t('certHub.cli.title')}
            items={certDetailCommands(
              activeClient(),
              appName,
              domain,
              cert?.source,
              Boolean(library),
            ).map((c) => ({ ...c, label: t(`certHub.cli.${c.id}`) }))}
          />
        </div>
      ) : null}
    </div>
  )
}

/** In-place certificate detail: facts, names, what uses it, actions and CLI. */
export function CertDetailSheet({
  row,
  onClose,
}: {
  row: CertificateCenterRow | undefined
  onClose: () => void
}) {
  const { t } = useTranslation('https')
  return (
    <Sheet
      open={row !== undefined}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent className="data-[side=right]:sm:max-w-lg">
        {row ? (
          <>
            <SheetHeader className="border-b border-border pr-12">
              <SheetTitle className="flex min-w-0 items-center gap-2">
                <IssuerLogo issuer={row.cert?.issuer} kind={row.cert?.kind} />
                <TruncatedText
                  as="span"
                  text={row.domain}
                  className="truncate font-mono"
                />
              </SheetTitle>
              <SheetDescription>
                {t('certHub.detail.description')}
              </SheetDescription>
            </SheetHeader>
            <DetailBody row={row} />
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}

// ref: 319caa220e90
