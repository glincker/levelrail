import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { RenewCertButton } from '../domains/RenewCertButton'
import {
  FIX_TARGETS,
  type HealthItem,
  type ItemState,
} from '../../lib/domainDetailChecks'
import type { DomainDetail } from '../../types/domainDetail'

// Shape plus word, so status never relies on colour alone.
const SHAPE: Record<ItemState, string> = {
  ok: 'rounded-full bg-tone-success-solid',
  warn: 'rotate-45 rounded-xs bg-tone-warning-solid',
  fail: 'rounded-xs bg-tone-danger-solid',
  checking:
    'rounded-full border border-muted-foreground motion-safe:animate-pulse',
}

export function StateDot({ state }: Readonly<{ state: ItemState }>) {
  return (
    <span
      aria-hidden="true"
      className={cn('inline-block size-2.5 shrink-0', SHAPE[state])}
    />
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
  const label = t(`fix.${check.id}`)
  if (target.kind === 'renew') {
    return detail.app ? (
      <RenewCertButton app={detail.app.name} domain={detail.hostname} />
    ) : null
  }
  const cls = buttonVariants({ variant: 'outline', size: 'xs' })
  if (target.kind === 'app') {
    return detail.app ? (
      <Link to="/apps/$name" params={{ name: detail.app.name }} className={cls}>
        {label}
      </Link>
    ) : null
  }
  return (
    <Link
      to="/hubs/cloudflare"
      search={{ tab: target.tab, zone: detail.cloudflare?.zone_id }}
      className={cls}
    >
      {label}
    </Link>
  )
}

export function HealthRow({
  items,
  detail,
}: Readonly<{ items: HealthItem[]; detail: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  return (
    <ul
      aria-label={t('health.title')}
      className="flex flex-wrap gap-x-5 gap-y-2 rounded-lg bg-muted/40 px-4 py-3"
    >
      {items.map((item) => (
        <li key={item.key} className="flex items-center gap-2 text-sm">
          <StateDot state={item.state} />
          <span className="font-medium">{t(`health.${item.key}`)}</span>
          <span className="text-muted-foreground">
            {t(`state.${item.state}`)}
            {item.key === 'cert' && item.value !== undefined
              ? ` · ${t('health.days', { n: item.value })}`
              : ''}
            {item.key === 'reachable' && item.value !== undefined
              ? ` · ${t('health.latency', { ms: item.value })}`
              : ''}
          </span>
          <FixButton item={item} detail={detail} />
        </li>
      ))}
    </ul>
  )
}

// ref: 534b52c62cc3
