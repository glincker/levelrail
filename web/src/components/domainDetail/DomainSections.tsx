import { lazy, Suspense, useMemo, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { BrandBadge } from '../brand/BrandBadge'
import { CertTypeBadge } from '../brand/CertBadges'
import { DetachHost } from '../domainAttach/DomainAttachActions'
import { RenewCertButton } from '../domains/RenewCertButton'
import { chartPalette } from '../../lib/chartPalette'
import { formatDateTime, formatNumber } from '../../lib/formatDate'
import type { TimeBucket } from '../charts/chartKitModel'
import type { DomainDetail } from '../../types/domainDetail'

const TimeAreaChart = lazy(() => import('../charts/TimeAreaChart'))
const HOUR_MS = 3_600_000

export function Section({
  id,
  title,
  action,
  children,
}: Readonly<{
  id: string
  title: string
  action?: ReactNode
  children: ReactNode
}>) {
  return (
    <section
      aria-labelledby={`dd-${id}`}
      className="min-w-0 space-y-3 rounded-lg bg-muted/40 p-4"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 id={`dd-${id}`} className="text-sm font-semibold">
          {title}
        </h2>
        {action}
      </div>
      {children}
    </section>
  )
}

function Row({
  label,
  children,
}: Readonly<{ label: string; children: ReactNode }>) {
  return (
    <div className="flex items-center justify-between gap-3 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 truncate text-right">{children}</dd>
    </div>
  )
}

function HubLink({
  tab,
  zone,
  children,
  extra,
}: Readonly<{
  tab: string
  zone?: string
  children: ReactNode
  extra?: Record<string, string>
}>) {
  return (
    <Link
      to="/hubs/cloudflare"
      search={{ tab, zone, ...extra }}
      className={buttonVariants({ variant: 'ghost', size: 'xs' })}
    >
      {children}
    </Link>
  )
}

export function RoutingSection({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const zone = d.cloudflare?.zone_id
  const [detaching, setDetaching] = useState(false)
  return (
    <Section id="routing" title={t('routing.title')}>
      <dl className="space-y-1.5">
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
        {d.app ? <Row label={t('routing.target')}>{d.app.target}</Row> : null}
        {d.cloudflare ? (
          <Row label={t('routing.proxied')}>
            {d.cloudflare.proxied ? t('on') : t('off')}
          </Row>
        ) : null}
      </dl>
      <div className="flex flex-wrap gap-2">
        {d.app ? (
          <button
            type="button"
            className={buttonVariants({ variant: 'outline', size: 'xs' })}
            onClick={() => setDetaching(true)}
          >
            {t('routing.detach')}
          </button>
        ) : null}
        {zone ? (
          <HubLink tab="dns" zone={zone}>
            {t('routing.editDns')}
          </HubLink>
        ) : null}
      </div>
      {detaching && d.app ? (
        <Suspense fallback={null}>
          <DetachHost
            appId={d.app.id}
            hostname={d.hostname}
            onClose={() => setDetaching(false)}
          />
        </Suspense>
      ) : null}
    </Section>
  )
}

export function DnsSection({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const records = d.dns?.records ?? []
  return (
    <Section
      id="dns"
      title={t('dns.title')}
      action={
        <HubLink tab="dns" zone={d.cloudflare?.zone_id}>
          {t('dns.edit')}
        </HubLink>
      }
    >
      {records.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('dns.empty')}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <caption className="sr-only">{t('dns.title')}</caption>
            <thead className="text-muted-foreground">
              <tr>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('dns.type')}
                </th>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('dns.name')}
                </th>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('dns.content')}
                </th>
                <th scope="col" className="py-1 font-medium">
                  {t('dns.flags')}
                </th>
              </tr>
            </thead>
            <tbody>
              {records.map((r) => (
                <tr key={r.id}>
                  <td className="py-1 pr-3 font-mono text-xs">{r.type}</td>
                  <td className="py-1 pr-3">{r.name}</td>
                  <td
                    className="max-w-56 truncate py-1 pr-3 font-mono text-xs"
                    title={r.content}
                  >
                    {r.content}
                  </td>
                  <td className="flex flex-wrap gap-1 py-1">
                    {r.proxied ? (
                      <Badge variant="info">{t('dns.proxied')}</Badge>
                    ) : null}
                    {r.drift ? (
                      <Badge variant="warning">{t('dns.drift')}</Badge>
                    ) : null}
                    <Badge variant="muted">
                      {t('dns.managedBy', { by: r.managed_by })}
                    </Badge>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  )
}

export function CertSection({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const c = d.certificate
  if (!c) return null
  return (
    <Section id="cert" title={t('cert.title')}>
      <dl className="space-y-1.5">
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
      {d.app ? <RenewCertButton app={d.app.name} domain={d.hostname} /> : null}
    </Section>
  )
}

export function SecuritySection({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const s = d.security
  if (!s) return null
  return (
    <Section
      id="security"
      title={t('security.title')}
      action={
        <HubLink tab="security" zone={d.cloudflare?.zone_id}>
          {t('security.change')}
        </HubLink>
      }
    >
      <dl className="space-y-1.5">
        <Row label={t('security.ssl')}>{s.ssl}</Row>
        <Row label={t('security.alwaysHttps')}>
          {s.always_https ? t('on') : t('off')}
        </Row>
        <Row label={t('security.minTls')}>{s.min_tls}</Row>
        <Row label={t('security.hsts')}>{s.hsts ? t('on') : t('off')}</Row>
      </dl>
    </Section>
  )
}

export function TrafficSection({ d }: Readonly<{ d: DomainDetail }>) {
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
    <Section id="traffic" title={t('traffic.title')}>
      <dl className="space-y-1.5">
        <Row label={t('traffic.requests')}>{formatNumber(a.requests_24h)}</Row>
        <Row label={t('traffic.cached')}>{`${Math.round(a.cached_pct)}%`}</Row>
        <Row label={t('traffic.errors')}>{formatNumber(a.errors_5xx_24h)}</Row>
      </dl>
      {buckets.length > 1 ? (
        <div className="h-32">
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
    </Section>
  )
}

export function ActivitySection({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  if (d.activity.length === 0) return null
  return (
    <Section
      id="activity"
      title={t('activity.title')}
      action={
        <HubLink
          tab="activity"
          extra={d.cloudflare ? { fzone: d.cloudflare.zone_id } : undefined}
        >
          {t('activity.all')}
        </HubLink>
      }
    >
      <ul className="space-y-1.5 text-sm">
        {d.activity.slice(0, 10).map((row, i) => (
          <li key={row.id ?? i} className="flex justify-between gap-3">
            <span className="min-w-0 truncate">
              {row.summary ?? row.action}
            </span>
            {row.at ? (
              <time
                dateTime={row.at}
                className="shrink-0 text-muted-foreground"
              >
                {formatDateTime(row.at)}
              </time>
            ) : null}
          </li>
        ))}
      </ul>
    </Section>
  )
}

export function ConnectSection() {
  const { t } = useTranslation('domainDetail')
  return (
    <Section
      id="connect"
      title={t('connect.title')}
      action={<HubLink tab="token">{t('connect.cta')}</HubLink>}
    >
      <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
        <li>{t('connect.step1')}</li>
        <li>{t('connect.step2')}</li>
        <li>{t('connect.step3')}</li>
      </ol>
    </Section>
  )
}

// ref: 49e9d0b74844
