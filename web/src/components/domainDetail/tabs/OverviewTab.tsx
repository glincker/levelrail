import { lazy, Suspense, useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { BrandBadge } from '../../brand/BrandBadge'
import { CertTypeBadge } from '../../brand/CertBadges'
import { SecurityForm } from '../../cloudflareHub/tabs/SecurityTab'
import { RenewCertButton } from '../../domains/RenewCertButton'
import type { TimeBucket } from '../../charts/chartKitModel'
import { chartPalette } from '../../../lib/chartPalette'
import { formatDateTime, formatNumber } from '../../../lib/formatDate'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import { useZoneSecurity } from '../../../queries/cloudflareSecurity'
import type { DomainDetail } from '../../../types/domainDetail'
import { CopyValue, DetailCard, Row, StateDot } from '../parts'

const TimeAreaChart = lazy(() => import('../../charts/TimeAreaChart'))
const HOUR_MS = 3_600_000

function HubLink({
  tab,
  zone,
  children,
}: Readonly<{ tab: string; zone?: string; children: string }>) {
  return (
    <Link
      to="/hubs/cloudflare"
      search={{ tab, zone }}
      className={buttonVariants({ variant: 'ghost', size: 'xs' })}
    >
      {children}
    </Link>
  )
}

function RoutingCard({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  return (
    <DetailCard
      id="routing"
      title={t('routing.title')}
      action={
        d.dns ? (
          <Link
            to="/domains/$domain"
            params={{ domain: d.hostname }}
            search={{ app: '', tab: 'dns' }}
            className={buttonVariants({ variant: 'ghost', size: 'xs' })}
          >
            {t('routing.editDns')}
          </Link>
        ) : undefined
      }
    >
      <dl className="dd-dl">
        <Row label={t('routing.app')}>
          {d.app ? (
            <Link
              to="/apps/$name"
              params={{ name: d.app.name }}
              className="underline-offset-2 hover:underline"
            >
              {d.app.name}
            </Link>
          ) : (
            t('routing.none')
          )}
        </Row>
        {d.app ? (
          <Row label={t('routing.target')}>
            <span className="dd-mono">{d.app.target}</span>
          </Row>
        ) : null}
        {d.cloudflare ? (
          <Row label={t('routing.proxied')}>
            {d.cloudflare.proxied ? t('on') : t('off')}
          </Row>
        ) : null}
      </dl>
    </DetailCard>
  )
}

function CertCard({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const c = d.certificate
  if (!c) return null
  return (
    <DetailCard
      id="cert"
      title={t('cert.title')}
      action={
        d.app ? (
          <RenewCertButton app={d.app.name} domain={d.hostname} />
        ) : undefined
      }
    >
      <dl className="dd-dl">
        <Row label={t('cert.issuer')}>
          <BrandBadge slug={c.issuer} />
        </Row>
        <Row label={t('cert.kind')}>
          <CertTypeBadge type={c.kind} />
        </Row>
        <Row label={t('cert.expires')}>
          {formatDateTime(c.not_after)} · {t('health.days', { n: c.days_left })}
        </Row>
        <Row label={t('cert.autoRenew')}>
          {c.auto_renew ? t('on') : t('off')}
        </Row>
      </dl>
    </DetailCard>
  )
}

function SecurityCard({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const { t: tHub } = useTranslation('cloudflareHub')
  const zoneId = d.cloudflare?.zone_id ?? ''
  const live = useZoneSecurity(zoneId)
  const can = useCloudflareCan('cloudflare.edge.write', `zone:${zoneId}`)
  const s = d.security
  if (!s) return null
  return (
    <DetailCard id="security" title={t('security.title')}>
      {live.data ? (
        <SecurityForm
          key={zoneId}
          data={live.data}
          zoneId={zoneId}
          zoneName={d.cloudflare?.zone ?? d.hostname}
          canWrite={can}
          reason={tHub('security.needsGrant')}
        />
      ) : (
        <dl className="dd-dl">
          <Row label={t('security.ssl')}>{s.ssl}</Row>
          <Row label={t('security.alwaysHttps')}>
            {s.always_https ? t('on') : t('off')}
          </Row>
          <Row label={t('security.minTls')}>{s.min_tls}</Row>
          <Row label={t('security.hsts')}>{s.hsts ? t('on') : t('off')}</Row>
        </dl>
      )}
    </DetailCard>
  )
}

function TrafficCard({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const a = d.analytics
  const [now] = useState(() => Date.now())
  const buckets = useMemo<TimeBucket[]>(() => {
    const line = a?.sparkline ?? []
    const end = Math.floor(now / HOUR_MS) * HOUR_MS
    return line.map((n, i) => ({
      ts: end - (line.length - 1 - i) * HOUR_MS,
      requests: n,
    }))
  }, [a, now])
  if (!a) return null
  return (
    <DetailCard id="traffic" title={t('traffic.title')}>
      <dl className="dd-dl">
        <Row label={t('traffic.requests')}>{formatNumber(a.requests_24h)}</Row>
        <Row label={t('traffic.cached')}>{`${Math.round(a.cached_pct)}%`}</Row>
        <Row label={t('traffic.errors')}>{formatNumber(a.errors_5xx_24h)}</Row>
      </dl>
      {buckets.length > 1 ? (
        <div className="dd-chart">
          <Suspense fallback={null}>
            <TimeAreaChart
              buckets={buckets}
              step="hour"
              label={t('traffic.chart')}
              series={[
                {
                  key: 'requests',
                  name: t('traffic.requests'),
                  color: chartPalette.primary,
                },
              ]}
            />
          </Suspense>
        </div>
      ) : null}
    </DetailCard>
  )
}

function TunnelCard({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const tn = d.tunnel
  if (!tn) return null
  return (
    <DetailCard
      id="tunnel"
      title={t('tunnel.title')}
      action={
        <HubLink tab="tunnels" zone={d.cloudflare?.zone_id}>
          {t('tunnel.open')}
        </HubLink>
      }
    >
      <dl className="dd-dl">
        <Row label={t('tunnel.name')}>{tn.name}</Row>
        <Row label={t('tunnel.status')}>
          <StateDot state={tn.healthy ? 'ok' : 'fail'} />
          {tn.healthy ? t('tunnel.healthy') : t('tunnel.unhealthy')}
        </Row>
        <Row label={t('tunnel.route')}>
          <span className="dd-mono">{tn.route}</span>
        </Row>
      </dl>
    </DetailCard>
  )
}

function ZoneCard({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const cf = d.cloudflare
  if (!cf) return null
  return (
    <DetailCard
      id="zone"
      title={t('zone.title')}
      action={
        <HubLink tab="zones" zone={cf.zone_id}>
          {t('actions.hub')}
        </HubLink>
      }
    >
      <dl className="dd-dl">
        <Row label={t('zone.status')}>
          <Badge variant={cf.status === 'active' ? 'success' : 'muted'}>
            {cf.status}
          </Badge>
        </Row>
        <Row label={t('zone.plan')}>{cf.plan}</Row>
        {cf.nameservers.map((ns) => (
          <Row key={ns} label={t('zone.nameserver')}>
            <CopyValue value={ns} />
          </Row>
        ))}
      </dl>
    </DetailCard>
  )
}

function ConnectCard() {
  const { t } = useTranslation('domainDetail')
  return (
    <DetailCard
      id="connect"
      title={t('connect.title')}
      action={<HubLink tab="token">{t('connect.cta')}</HubLink>}
    >
      <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
        <li>{t('connect.step1')}</li>
        <li>{t('connect.step2')}</li>
        <li>{t('connect.step3')}</li>
      </ol>
    </DetailCard>
  )
}

export default function OverviewTab({ d }: Readonly<{ d: DomainDetail }>) {
  return (
    <div className="dd-grid">
      <RoutingCard d={d} />
      <CertCard d={d} />
      <SecurityCard d={d} />
      <TrafficCard d={d} />
      <TunnelCard d={d} />
      <ZoneCard d={d} />
      {d.cloudflare === null && d.source === 'levelrail' ? (
        <ConnectCard />
      ) : null}
    </div>
  )
}

// ref: c195f991ad10
