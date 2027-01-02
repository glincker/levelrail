import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { DomainDnsFix } from '../dns/DomainDnsFix'
import { RenewCertButton } from '../domains/RenewCertButton'
import {
  FIX_TARGETS,
  type HealthItem,
  type ItemKey,
} from '../../lib/domainDetailChecks'
import type { DomainDetail } from '../../types/domainDetail'
import { StateDot } from './parts'

const STRIP_KEYS: readonly ItemKey[] = ['dns', 'https', 'cert', 'reachable']
const CERT_BAR_DAYS = Number(import.meta.env.VITE_DOMAIN_CERT_BAR_DAYS || 90)

function barState(days: number): 'ok' | 'warn' | 'fail' {
  if (days <= 0) return 'fail'
  return days < 14 ? 'warn' : 'ok'
}

export function HealthStrip({ items }: Readonly<{ items: HealthItem[] }>) {
  const { t } = useTranslation('domainDetail')
  const shown = items.filter((i) => STRIP_KEYS.includes(i.key))
  return (
    <ul aria-label={t('health.title')} className="dd-strip">
      {shown.map((item) => (
        <li key={item.key} className="dd-tile">
          <span className="dd-tile-label">{t(`health.${item.key}`)}</span>
          <span className="dd-tile-main">
            <StateDot state={item.state} />
            {t(`state.${item.state}`)}
          </span>
          {item.key === 'cert' && item.value !== undefined ? (
            <>
              <progress
                className="dd-bar"
                max={CERT_BAR_DAYS}
                value={Math.max(0, Math.min(item.value, CERT_BAR_DAYS))}
                data-state={barState(item.value)}
                aria-label={t('cert.validity')}
              />
              <span className="dd-tile-sub">
                {t('health.days', { n: item.value })}
              </span>
            </>
          ) : null}
          {item.key === 'reachable' ? (
            <span className="dd-tile-sub">
              {item.value === undefined
                ? t('health.checking')
                : t('health.latency', { ms: item.value })}
            </span>
          ) : null}
        </li>
      ))}
    </ul>
  )
}

function FixButton({
  item,
  detail,
}: Readonly<{ item: HealthItem; detail: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const check = item.check
  if (!check) return null
  const target = FIX_TARGETS[check.id]
  if (target.kind === 'renew') {
    return detail.app ? (
      <RenewCertButton app={detail.app.name} domain={detail.hostname} />
    ) : null
  }
  const cls = buttonVariants({ variant: 'outline', size: 'xs' })
  const label = t(`fix.${check.id}`)
  const link = (
    <Link
      to="/hubs/cloudflare"
      search={{
        tab: target.kind === 'hub' ? target.tab : undefined,
        zone: detail.cloudflare?.zone_id,
      }}
      className={cls}
    >
      {label}
    </Link>
  )
  if (target.kind === 'app') {
    return detail.app ? (
      <Link to="/apps/$name" params={{ name: detail.app.name }} className={cls}>
        {label}
      </Link>
    ) : null
  }
  const missing = check.id === 'dns_not_resolving' || check.id === 'dns_drift'
  return missing && detail.app ? (
    <DomainDnsFix
      app={detail.app.name}
      domain={detail.hostname}
      fallback={link}
    />
  ) : (
    link
  )
}

export function NeedsAttention({
  items,
  detail,
}: Readonly<{ items: HealthItem[]; detail: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const failing = items.filter(
    (i) => i.check !== undefined && i.state !== 'ok' && i.state !== 'checking',
  )
  if (failing.length === 0) return null
  return (
    <section aria-labelledby="dd-attention" className="dd-attention">
      <h2 id="dd-attention" className="dd-card-title">
        {t('attention.title', { count: failing.length })}
      </h2>
      <ul className="dd-timeline">
        {failing.map((item) => (
          <li key={item.key} className="dd-attention-row">
            <StateDot state={item.state} />
            <div className="min-w-0 flex-[1_1_14rem]">
              <p className="font-medium">
                {t(`issue.${item.check?.id}.title`, {
                  host: detail.hostname,
                  defaultValue: item.check?.message,
                })}
              </p>
              <p className="text-muted-foreground">
                {t(`issue.${item.check?.id}.hint`, { defaultValue: '' })}
              </p>
            </div>
            <FixButton item={item} detail={detail} />
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: ca2e2516772a
