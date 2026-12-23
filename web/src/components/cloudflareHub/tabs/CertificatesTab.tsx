import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatRelativeTime } from '../../../lib/relativeTime'
import { hasCode, isCfUnavailable } from '../../../queries/cloudflareApi'
import { canDo, useGrantsMe } from '../../../queries/cloudflareGrants'
import {
  useCertificates,
  type CertSource,
  type CertZone,
  type EdgeCert,
  type OriginCert,
} from '../../../queries/cloudflareCerts'
import { BrandBadge } from '../../brand/BrandBadge'
import { CertStatusBadge, CertTypeBadge } from '../../brand/CertBadges'
import { IssueSheet } from '../certs/IssueSheet'
import { RevokeDialog } from '../certs/RevokeDialog'
import { SslModeControl } from '../certs/SslModeControl'
import {
  expiryState,
  installLabel,
  useCertWarnDays,
  type ExpiryState,
} from '../certs/certModel'
import type { CloudflareTabProps } from '../tabRegistry'
import { TruncatedText } from '@/components/ui/TruncatedText'

const EXPIRY_VARIANT: Record<ExpiryState, 'muted' | 'warning' | 'destructive'> =
  {
    ok: 'muted',
    warn: 'warning',
    expired: 'destructive',
  }

function ExpiryChip({ iso }: Readonly<{ iso: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const warnDays = useCertWarnDays()
  const state = expiryState(iso, warnDays)
  return (
    <Badge variant={EXPIRY_VARIANT[state]}>
      {state === 'expired'
        ? t('certs.expired')
        : t('certs.expires', { when: formatRelativeTime(iso) })}
    </Badge>
  )
}

function EdgeRow({ cert }: Readonly<{ cert: EdgeCert }>) {
  const { t } = useTranslation('cloudflareHub')
  const warnDays = useCertWarnDays()
  return (
    <li className="flex flex-wrap items-center gap-x-2 gap-y-1 py-1 text-sm">
      <CertTypeBadge type={cert.type} />
      <TruncatedText
        as="span"
        text={cert.hosts.join(', ')}
        className="min-w-0 flex-1 truncate font-mono text-xs"
      />
      <BrandBadge slug={cert.authority} size="xs" />
      <CertStatusBadge
        status={cert.status}
        expiresAt={cert.expires_at}
        warnDays={warnDays}
      />
      <span className="text-xs text-muted-foreground">
        {t('certs.expires', { when: formatRelativeTime(cert.expires_at) })}
      </span>
    </li>
  )
}

function OriginRow({
  cert,
  canWrite,
  onRevoke,
}: Readonly<{ cert: OriginCert; canWrite: boolean; onRevoke: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <li className="flex flex-wrap items-center gap-x-2 gap-y-1 py-1 text-sm">
      <CertTypeBadge type="origin" />
      <Badge variant="outline">{t(`certs.keyType.${cert.key_type}`)}</Badge>
      <TruncatedText
        as="span"
        text={cert.hosts.join(', ')}
        className="min-w-0 flex-1 truncate font-mono text-xs"
      />
      {cert.installed.map((i) => (
        <Badge key={installLabel(i)} variant="info">
          {installLabel(i)}
        </Badge>
      ))}
      {cert.levelrail_managed ? (
        <Badge variant="accent">{t('certs.managed')}</Badge>
      ) : null}
      <ExpiryChip iso={cert.expires_at} />
      {cert.levelrail_managed && canWrite ? (
        <Button type="button" size="sm" variant="ghost" onClick={onRevoke}>
          {t('certs.revoke.action')}
        </Button>
      ) : null}
    </li>
  )
}

function ZoneCard({
  zone,
  canWrite,
  canIssue,
  issueReason,
  onIssue,
  onRevoke,
}: Readonly<{
  zone: CertZone
  canWrite: boolean
  canIssue: boolean
  issueReason: string
  onIssue: () => void
  onRevoke: (c: OriginCert) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <li className="grid gap-2 rounded-xl bg-muted/40 p-3">
      <h3 className="font-mono text-sm font-medium">{zone.zone}</h3>
      <SslModeControl zone={zone} canWrite={canWrite} />
      <section aria-label={t('certs.edge')} className="grid gap-0.5">
        <h4 className="text-xs font-medium text-muted-foreground">
          {t('certs.edge')}
        </h4>
        {zone.edge.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('certs.none')}</p>
        ) : (
          <ul>
            {zone.edge.map((c) => (
              <EdgeRow key={c.id} cert={c} />
            ))}
          </ul>
        )}
      </section>
      <section aria-label={t('certs.origin')} className="grid gap-0.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 className="text-xs font-medium text-muted-foreground">
            {t('certs.origin')}
          </h4>
          <div className="flex items-center gap-2">
            {canWrite && !canIssue ? (
              <span className="text-xs text-muted-foreground">
                {issueReason}
              </span>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!canWrite || !canIssue}
              onClick={onIssue}
            >
              {t('certs.issue.action')}
            </Button>
          </div>
        </div>
        {zone.origin.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('certs.none')}</p>
        ) : (
          <ul>
            {zone.origin.map((c) => (
              <OriginRow
                key={c.id}
                cert={c}
                canWrite={canWrite}
                onRevoke={() => onRevoke(c)}
              />
            ))}
          </ul>
        )}
      </section>
    </li>
  )
}

const SOURCE_KEY = {
  unavailable: 'certs.source.unavailable',
  forbidden: 'certs.source.forbidden',
  not_connected: 'certs.source.notConnected',
} as const satisfies Record<Exclude<CertSource, 'ok'>, string>

export default function CertificatesTab({
  canWrite,
  focus,
}: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const certs = useCertificates()
  const me = useGrantsMe()
  const [issueZone, setIssueZone] = useState<CertZone | null>(null)
  const [revoking, setRevoking] = useState<OriginCert | null>(null)
  if (certs.isPending) return <TableSkeleton columnCount={3} />
  if (certs.isError) {
    if (isCfUnavailable(certs.error)) return null
    return (
      <p className="text-sm text-muted-foreground">
        {hasCode(certs.error, 'missing_grant')
          ? t('certs.noAccess')
          : t('certs.loadError')}
      </p>
    )
  }
  const { sources } = certs.data
  // A deep link from an app narrows to the zone that owns its host.
  const host = focus?.q?.toLowerCase()
  const zones = host
    ? certs.data.zones.filter(
        (z) => host === z.zone || host.endsWith(`.${z.zone}`),
      )
    : certs.data.zones
  const edgeWrite = canWrite || canDo(me.data, 'cloudflare.edge.write')
  const root = me.data?.root === true
  const source = sources.cloudflare
  return (
    <div className="grid gap-2">
      {source !== 'ok' ? (
        <p className="text-sm text-muted-foreground">{t(SOURCE_KEY[source])}</p>
      ) : null}
      {zones.length === 0 && source === 'ok' ? (
        <EmptyState
          icon={<LockGlassIcon className="size-6" />}
          title={t('certs.empty')}
          description={t('certs.emptyBody')}
        />
      ) : (
        <ul aria-label={t('tabs.certificates')} className="grid gap-2">
          {zones.map((z) => (
            <ZoneCard
              key={z.zone_id}
              zone={z}
              canWrite={edgeWrite}
              canIssue={root}
              issueReason={t('certs.issue.rootOnly')}
              onIssue={() => setIssueZone(z)}
              onRevoke={setRevoking}
            />
          ))}
        </ul>
      )}
      {issueZone ? (
        <IssueSheet zone={issueZone} onClose={() => setIssueZone(null)} />
      ) : null}
      {revoking ? (
        <RevokeDialog cert={revoking} onClose={() => setRevoking(null)} />
      ) : null}
    </div>
  )
}

// ref: 7040372b6240
